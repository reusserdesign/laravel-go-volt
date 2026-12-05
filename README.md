# Volt for Laravel for Go

Functional Livewire components for [Laravel for Go](https://go.laravel.com), after [Livewire Volt](https://github.com/livewire/volt): a component's state, actions, computed values, hooks, validation rules, layout, title, and template defined together in one place, on top of [laravel-go-livewire](https://github.com/reusserdesign/laravel-go-livewire).

## Install

```shell
go get github.com/reusserdesign/laravel-go-volt
```

Define a component with `volt.Component`. Its second argument is the initial state, as `state([...])`; its exported fields are the component's properties:

```go
package components

import volt "github.com/reusserdesign/laravel-go-volt"

type CounterState struct {
	Count int `json:"count"`
}

var Counter = volt.Component("counter", CounterState{}, func(v *volt.Builder[CounterState]) {
	v.Action("increment", func(c *volt.Ctx[CounterState]) {
		c.State.Count++
	})
	v.Computed("double", func(c *volt.Ctx[CounterState]) any {
		return c.State.Count * 2
	})
	v.Template(`
		<div>
			<h1>{{.count}} × 2 = {{.double}}</h1>
			<button wire:click="increment">+</button>
		</div>`)
})
```

Volt components are Livewire components, so register them with Livewire, and install Volt beside it for `make:volt`:

```go
Packages: []laravel.Package{
	livewire.New(livewire.Components(components.All...)),
	volt.New(),
},
```

## The functional API

| Volt (PHP) | Here |
| --- | --- |
| `state(['count' => 0])` | The initial state value; each instance gets a deep copy. `wire:",locked"` locks a field, as `->locked()`. |
| `action(fn)` / closures | `v.Action(name, fn)`. `fn` takes a `*volt.Ctx[S]` (after an optional `context.Context`) and then the call's arguments, converted from JSON; it may return a value, an error, or both. |
| `computed(fn)` | `v.Computed(name, fn)` |
| `with(...)` | `v.With(fn)` |
| `mount`, `boot`, `booted`, `hydrate`, `dehydrate` | `v.Mount`, `v.Boot`, `v.Booted`, `v.Hydrate`, `v.Dehydrate` |
| `updating(['title' => fn])`, `updated(...)` | `v.Updating(fn, "title")`, `v.Updated(fn, "title")`; without properties they run for every update |
| `rules([...])` | `v.Rules(func(s *S) validation.Rules)` with `go.laravel.com/validation`; validate with `c.Validate(ctx)` |
| `on(['event' => fn])` | `v.On(event, action)` |
| `layout()`, `title()` | `v.Layout(view)`, `v.Title(text)`, `v.TitleFunc(fn)` |
| `#[Lazy]`, `placeholder()` | `v.Lazy()`, `v.Placeholder(markup)` |
| `$this->dispatch()`, `redirect()`, `addError()`, ... | `c.Dispatch`, `c.Redirect`, `c.AddError`, ...: `Ctx` embeds the `*livewire.Component` |
| `Volt::route('/counter', 'counter')` | `volt.Route(route, "/counter", "counter")` |
| `Volt::mount([...paths])` | `volt.Mount(fsys, defined...)` |
| `Volt::test('counter')` | `volttest.Test(t, client, "counter")` |

Templates receive the state's properties by wire name (the `wire` tag, else the `json` tag, else the field name), the computed values, and the `With` data, so `{{.count}}` reads as Blade's `{{ $count }}`. Without `v.Template`, `v.View(name)` renders a view, and without either the component renders the view named after it, such as `resources/views/livewire/counter.html`.

## Differences from PHP

PHP's Volt compiles the `<?php ... ?>` block at the top of a Blade file into a Livewire class. Go has no Blade and compiles ahead of time, so there is no single-file component: a Volt component is one Go definition, with its template inline (`v.Template`) or in a view beside it. The functional API is the same idea, typed: the state is a struct `S` instead of loose variables, actions and hooks are Go functions that receive a `*volt.Ctx[S]`, and mistakes such as an action with the wrong signature fail when the definition is built rather than at request time.

`volt.Mount` adapts `Volt::mount`: it walks an `fs.FS` of `.html` views and returns a definition for each, named by its path (`pages/about.html` is `pages.about`). A view that a Go definition already covers keeps that definition; any other becomes a stateless, template-only component. Pass the result to `livewire.Components`.

Not ported: the class-based API inside Blade files (write an ordinary Livewire component instead), `protect()` (use an unexported Go function), `js()`, `form()`, `uses()` traits, `usesPagination()`, the Folio integration, and `volt:install` (there is no service provider to publish; installing the package is enough). File uploads need nothing like `usesFileUploads()`: a `*livewire.TemporaryUpload` field just works.

## Commands

`laravel make:volt posts.create` writes `components/posts_create.go` with a `volt.Component` definition, `resources/views/livewire/posts/create.html`, and adds `PostsCreate` to `components.All`. `--inline` puts the template in the definition, `--test` adds a `volttest` test, and `--force` overwrites.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `VOLT_COMPONENTS_PATH` | `components` | Where `make:volt` writes definitions |
| `VOLT_VIEW_PATH` | `livewire` | Where `make:volt` writes views |

Every Livewire setting (`LIVEWIRE_*`) applies to Volt components too.

## Testing

```go
func TestCounter(t *testing.T) {
	volttest.Test(t, tests.New(t), "counter").
		AssertSee("0").
		Call("increment").
		AssertSet("count", 1).
		AssertSee("2")
}
```

`volttest.Test` returns livewiretest's `Testable`, with all of its steps and assertions. `volttest.Get` requests a page and asserts it renders a component, as `assertSeeVolt`.

Run the package's own tests with:

```shell
go test -race ./...
```

## License

MIT.
