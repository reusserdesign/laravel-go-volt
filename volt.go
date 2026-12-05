// Package volt is a port of Livewire Volt to Laravel for Go: functional
// Livewire components defined in one place, with their state, actions,
// computed values, hooks, rules, and template side by side, on top of
// github.com/reusserdesign/laravel-go-livewire.
//
// PHP's Volt puts a component's logic in a Blade file. Go has no Blade, so a
// Volt component is a single Go definition, and its template lives beside
// it, inline or as a view:
//
//	type CounterState struct {
//		Count int `json:"count"`
//	}
//
//	var Counter = volt.Component("counter", CounterState{}, func(v *volt.Builder[CounterState]) {
//		v.Action("increment", func(c *volt.Ctx[CounterState]) {
//			c.State.Count++
//		})
//		v.Computed("double", func(c *volt.Ctx[CounterState]) any {
//			return c.State.Count * 2
//		})
//		v.Template(`<div>{{.count}} × 2 = {{.double}} <button wire:click="increment">+</button></div>`)
//	})
//
// Register the definition with Livewire like any component:
//
//	livewire.New(livewire.Components(Counter))
package volt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"reflect"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/view"

	livewire "github.com/reusserdesign/laravel-go-livewire"
)

// Package is the package, which adds the make:volt command. Install it
// beside Livewire in laravel.Options.Packages.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// Config is the package's settings.
type Config struct {
	// ComponentsDir is where make:volt writes components, relative to the
	// application's base path. VOLT_COMPONENTS_PATH sets it; it defaults to
	// "components", where make:livewire writes too.
	ComponentsDir string
	// ViewPrefix is where make:volt writes views, as a dotted view path.
	// VOLT_VIEW_PATH sets it; it defaults to "livewire".
	ViewPrefix string
}

// New returns the package. Each configure function changes the settings
// read from the environment.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: configure}
}

// Register installs the make:volt command.
func (v *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	v.config = Config{
		ComponentsDir: env.String("VOLT_COMPONENTS_PATH", "components"),
		ViewPrefix:    env.String("VOLT_VIEW_PATH", "livewire"),
	}
	for _, change := range v.configure {
		change(&v.config)
	}
	app.Commands(&MakeCommand{config: &v.config})

	return nil
}

// Route registers a full-page Volt component at uri, as Volt::route().
func Route(route *routing.Router, uri, name string) *routing.Route {
	return livewire.Route(route, uri, name)
}

// Ctx is what a component's functions receive: the component, for
// dispatching events, redirecting, and validating, and a pointer to its
// state, which they read and change.
type Ctx[S any] struct {
	*livewire.Component
	// State is the component's state. Its exported fields are the
	// component's properties.
	State *S
}

// Builder is a component's definition while define builds it. Each method
// stands for one of Volt's functions, such as state(), computed(), and
// mount().
type Builder[S any] struct {
	name        string
	initial     S
	actions     map[string]any
	computed    []computed[S]
	listeners   map[string]string
	with        func(c *Ctx[S]) map[string]any
	rules       func(s *S) validation.Rules
	template    string
	view        string
	layout      string
	title       func(c *Ctx[S]) string
	lazy        bool
	placeholder string
	boot        []func(c *Ctx[S]) error
	booted      []func(c *Ctx[S]) error
	mount       []func(c *Ctx[S], params livewire.Params) error
	hydrate     []func(c *Ctx[S]) error
	dehydrate   []func(c *Ctx[S]) error
	updating    []propertyHook[S]
	updated     []propertyHook[S]
	errs        []error
}

type computed[S any] struct {
	name string
	fn   func(c *Ctx[S]) any
}

type propertyHook[S any] struct {
	property string
	fn       func(c *Ctx[S], path string, value any) error
}

// Component defines a functional component named name whose state starts as
// initial, as a Volt file with state([...]) does. define declares
// everything else. Each instance gets its own copy of initial.
func Component[S any](name string, initial S, define func(v *Builder[S])) livewire.Definition {
	v := &Builder[S]{name: name, initial: initial, actions: map[string]any{}, listeners: map[string]string{}}
	if define != nil {
		define(v)
	}
	if err := errors.Join(v.errs...); err != nil {
		panic(fmt.Sprintf("volt: defining %s: %v", name, err))
	}

	return livewire.Definition{Name: name, New: func() livewire.Wired {
		c := &component[S]{def: v}
		c.state = copyState(v.initial)

		return c
	}}
}

// Action adds an action the browser may call by name, as an action()
// closure. fn's first parameter is a *Ctx[S], optionally after a
// context.Context; its other parameters receive the call's arguments,
// converted from JSON. fn may return nothing, a value, an error, or both.
//
//	v.Action("add", func(ctx context.Context, c *volt.Ctx[State], amount int) error {...})
func (v *Builder[S]) Action(name string, fn any) {
	t := reflect.TypeOf(fn)
	if t == nil || t.Kind() != reflect.Func {
		v.errs = append(v.errs, fmt.Errorf("the action %q must be a function", name))

		return
	}
	ctxType := reflect.TypeFor[*Ctx[S]]()
	first := 0
	if t.NumIn() > 0 && t.In(0) == reflect.TypeFor[context.Context]() {
		first = 1
	}
	if t.NumIn() <= first || t.In(first) != ctxType {
		v.errs = append(v.errs, fmt.Errorf("the action %q must take a %s first (after an optional context.Context)", name, ctxType))

		return
	}
	v.actions[name] = fn
}

// Computed adds a value the template reads by name, as computed(). It is
// computed once per render.
func (v *Builder[S]) Computed(name string, fn func(c *Ctx[S]) any) {
	v.computed = append(v.computed, computed[S]{name: name, fn: fn})
}

// With adds data the template reads, as with().
func (v *Builder[S]) With(fn func(c *Ctx[S]) map[string]any) {
	v.with = fn
}

// On maps a browser event to an action, as on().
func (v *Builder[S]) On(event, action string) {
	v.listeners[event] = action
}

// Rules sets the validation rules for the state, as rules(). Build them
// with validation.For on s:
//
//	v.Rules(func(s *State) validation.Rules {
//		return validation.For(s, rule.Field(&s.Title, rule.Required))
//	})
func (v *Builder[S]) Rules(fn func(s *S) validation.Rules) {
	v.rules = fn
}

// Template sets the component's inline html/template source. The template
// receives the state's properties by their wire names, the computed values,
// and the With data, so it reads {{.count}} as Blade reads {{ $count }}.
func (v *Builder[S]) Template(source string) {
	v.template = source
}

// View renders a view instead of an inline template, with the same data as
// [Builder.Template]. Without Template or View, the component renders the view
// named after it, such as livewire.counter.
func (v *Builder[S]) View(name string) {
	v.view = name
}

// Layout sets the layout a full-page component renders inside, as layout().
func (v *Builder[S]) Layout(name string) {
	v.layout = name
}

// Title sets a full-page component's title, as title().
func (v *Builder[S]) Title(title string) {
	v.title = func(*Ctx[S]) string { return title }
}

// TitleFunc sets a title computed from the component, as title(fn).
func (v *Builder[S]) TitleFunc(fn func(c *Ctx[S]) string) {
	v.title = fn
}

// Lazy makes the component lazy, as #[Lazy].
func (v *Builder[S]) Lazy() {
	v.lazy = true
}

// Placeholder sets the HTML a lazy component shows while it loads, as
// placeholder().
func (v *Builder[S]) Placeholder(markup string) {
	v.placeholder = markup
}

// Boot adds a hook that runs at the start of every request, as boot().
func (v *Builder[S]) Boot(fn func(c *Ctx[S]) error) { v.boot = append(v.boot, fn) }

// Booted adds a hook that runs after mount or hydrate, as booted().
func (v *Builder[S]) Booted(fn func(c *Ctx[S]) error) { v.booted = append(v.booted, fn) }

// Mount adds a hook that runs when the component first renders, as mount().
// Mount parameters that match a property are assigned before it runs.
func (v *Builder[S]) Mount(fn func(c *Ctx[S], params livewire.Params) error) {
	v.mount = append(v.mount, fn)
}

// Hydrate adds a hook that runs on every update request, as hydrate().
func (v *Builder[S]) Hydrate(fn func(c *Ctx[S]) error) { v.hydrate = append(v.hydrate, fn) }

// Dehydrate adds a hook that runs at the end of every request, as
// dehydrate().
func (v *Builder[S]) Dehydrate(fn func(c *Ctx[S]) error) { v.dehydrate = append(v.dehydrate, fn) }

// Updating adds a hook that runs before the browser changes a property, as
// updating(). With properties, it runs only for those (by wire name, and
// paths inside them).
func (v *Builder[S]) Updating(fn func(c *Ctx[S], path string, value any) error, properties ...string) {
	v.updating = append(v.updating, hooksFor(fn, properties)...)
}

// Updated adds a hook that runs after the browser changes a property, as
// updated(). With properties, it runs only for those.
func (v *Builder[S]) Updated(fn func(c *Ctx[S], path string, value any) error, properties ...string) {
	v.updated = append(v.updated, hooksFor(fn, properties)...)
}

func hooksFor[S any](fn func(c *Ctx[S], path string, value any) error, properties []string) []propertyHook[S] {
	if len(properties) == 0 {
		return []propertyHook[S]{{fn: fn}}
	}
	hooks := make([]propertyHook[S], len(properties))
	for i, p := range properties {
		hooks[i] = propertyHook[S]{property: p, fn: fn}
	}

	return hooks
}

// copyState returns a deep copy of initial, so instances share no slices or
// maps.
func copyState[S any](initial S) S {
	raw, err := json.Marshal(initial)
	if err != nil {
		return initial
	}
	var out S
	if err := json.Unmarshal(raw, &out); err != nil {
		return initial
	}

	return out
}

// component is a Volt component at runtime: a Livewire component whose
// state, actions, and template come from its definition.
type component[S any] struct {
	livewire.Component
	def   *Builder[S]
	state S
}

func (c *component[S]) ctx() *Ctx[S] {
	return &Ctx[S]{Component: &c.Component, State: &c.state}
}

func (c *component[S]) LivewireState() any { return &c.state }

func (c *component[S]) LivewireCall(ctx context.Context, method string, params []json.RawMessage) (any, bool, error) {
	fn, ok := c.def.actions[method]
	if !ok {
		return nil, false, nil
	}
	result, err := livewire.CallFunc(ctx, fn, []any{c.ctx()}, params)

	return result, true, err
}

func (c *component[S]) LivewireRules() validation.Rules {
	if c.def.rules == nil {
		return validation.Rules{}
	}

	return c.def.rules(&c.state)
}

// LivewireViewData returns the template's data: the state's properties by
// wire name, the computed values, and the With data.
func (c *component[S]) LivewireViewData(context.Context) (any, error) {
	data := map[string]any{}
	sv := reflect.ValueOf(&c.state).Elem()
	if sv.Kind() == reflect.Struct {
		for i := range sv.NumField() {
			f := sv.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			if name, ok := wireName(f); ok {
				data[name] = sv.Field(i).Interface()
			}
		}
	}
	vc := c.ctx()
	for _, cv := range c.def.computed {
		data[cv.name] = cv.fn(vc)
	}
	if c.def.with != nil {
		for k, val := range c.def.with(vc) {
			data[k] = val
		}
	}

	return data, nil
}

// wireName returns a field's wire name as Livewire names it.
func wireName(f reflect.StructField) (string, bool) {
	if tag, ok := f.Tag.Lookup("wire"); ok {
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" {
			return "", false
		}
		if name != "" {
			return name, true
		}
	}
	if tag, ok := f.Tag.Lookup("json"); ok {
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" {
			return "", false
		}
		if name != "" {
			return name, true
		}
	}

	return f.Name, true
}

func (c *component[S]) Render(ctx context.Context) (template.HTML, error) {
	data, err := c.LivewireViewData(ctx)
	if err != nil {
		return "", err
	}
	if c.def.template != "" {
		return livewire.RenderTemplate(ctx, c.def.template, data)
	}
	name := c.def.view
	if name == "" {
		name = livewire.From(ctx).ViewFor(c.Name())
	}
	out, err := view.Render(ctx, name, data)

	return template.HTML(out), err
}

func (c *component[S]) Listeners() map[string]string { return c.def.listeners }

func (c *component[S]) Lazy() bool { return c.def.lazy }

func (c *component[S]) Placeholder(context.Context) (template.HTML, error) {
	if c.def.placeholder == "" {
		return "<div></div>", nil
	}

	return template.HTML(c.def.placeholder), nil
}

func (c *component[S]) Layout() string { return c.def.layout }

func (c *component[S]) Title() string {
	if c.def.title == nil {
		return ""
	}

	return c.def.title(c.ctx())
}

func runAll[S any](hooks []func(c *Ctx[S]) error, c *Ctx[S]) error {
	for _, h := range hooks {
		if err := h(c); err != nil {
			return err
		}
	}

	return nil
}

func (c *component[S]) Boot(context.Context) error      { return runAll(c.def.boot, c.ctx()) }
func (c *component[S]) Booted(context.Context) error    { return runAll(c.def.booted, c.ctx()) }
func (c *component[S]) Hydrate(context.Context) error   { return runAll(c.def.hydrate, c.ctx()) }
func (c *component[S]) Dehydrate(context.Context) error { return runAll(c.def.dehydrate, c.ctx()) }

func (c *component[S]) Mount(_ context.Context, params livewire.Params) error {
	for _, h := range c.def.mount {
		if err := h(c.ctx(), params); err != nil {
			return err
		}
	}

	return nil
}

func (c *component[S]) Updating(_ context.Context, path string, value any) error {
	return runPropertyHooks(c.def.updating, c.ctx(), path, value)
}

func (c *component[S]) Updated(_ context.Context, path string, value any) error {
	return runPropertyHooks(c.def.updated, c.ctx(), path, value)
}

func runPropertyHooks[S any](hooks []propertyHook[S], c *Ctx[S], path string, value any) error {
	for _, h := range hooks {
		if h.property != "" && path != h.property && !strings.HasPrefix(path, h.property+".") {
			continue
		}
		if err := h.fn(c, path, value); err != nil {
			return err
		}
	}

	return nil
}

// Mount returns definitions for every .html view in fsys, as Volt::mount()
// registers a directory of components. A view whose name matches one of
// defined keeps that definition (which renders the view by default when
// fsys is the component view directory); every other view becomes a
// stateless component that renders the file. Names are paths without the
// extension, with dots for slashes: pages/about.html is pages.about.
func Mount(fsys fs.FS, defined ...livewire.Definition) ([]livewire.Definition, error) {
	have := map[string]bool{}
	defs := append([]livewire.Definition(nil), defined...)
	for _, d := range defined {
		have[d.Name] = true
	}
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		name := strings.ReplaceAll(strings.TrimSuffix(path, ".html"), "/", ".")
		if have[name] {
			return nil
		}
		source, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		src := string(source)
		defs = append(defs, Component(name, struct{}{}, func(v *Builder[struct{}]) {
			v.Template(src)
		}))
		have[name] = true

		return nil
	})

	return defs, err
}
