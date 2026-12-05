package volt_test

import (
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	volt "github.com/reusserdesign/laravel-go-volt"
	"github.com/reusserdesign/laravel-go-volt/volttest"
)

var folder = fstest.MapFS{
	"pages/contact.html": {Data: []byte(`<div>Contact us</div>`)},
	"by-convention.html": {Data: []byte(`<div>Hello {{.name}}</div>`)},
	"notes.txt":          {Data: []byte(`ignored`)},
}

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	defs, err := volt.Mount(folder, Counter, CreatePost, Lazy, ByConvention, About)
	if err != nil {
		t.Fatal(err)
	}

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{livewire.New(livewire.Components(defs...)), volt.New()},
		Views: fstest.MapFS{
			"livewire/by-convention.html": {Data: []byte(`<div>Hello {{.name}}</div>`)},
			"volt/create-post.html":       {Data: []byte(`<form wire:submit="save"><input wire:model="title"><p>{{.slug}}</p>{{with error "title"}}<em>{{.}}</em>{{end}}</form>`)},
			"layouts/app.html":            {Data: []byte(`<!DOCTYPE html><html><head><title>{{.Title}}</title></head><body>{{.Slot}}</body></html>`)},
		},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			volt.Route(route, "/posts/create", "posts.create")
			volt.Route(route, "/about", "pages.about")
			volt.Route(route, "/contact", "pages.contact")
		}},
	}, with...)
}

func TestStateActionsAndComputed(t *testing.T) {
	volttest.Test(t, newApp(t), "counter").
		AssertSee("Counter: 0", "Double: 0").
		AssertSet("step", 1).
		Call("increment").
		AssertSee("Counter: 1", "Double: 2").
		Set("step", "5").
		Call("increment").
		AssertSet("count", 6).
		Call("add", 4).
		AssertReturned(10).
		AssertDispatched("added", livewire.Params{"count": 10}).
		Call("add", -1).
		AssertStatus(500).
		Call("missing").
		AssertStatus(500)
}

func TestMountParamsAndHooks(t *testing.T) {
	volttest.Test(t, newApp(t), "counter", livewire.Params{"start": 3, "step": 2}).
		AssertSet("count", 3).
		AssertSet("step", 2).
		AssertSet("log", []string{"boot", "mount"}).
		Call("clear").
		Set("step", 3).
		AssertSet("log", []string{"boot", "hydrate", "updated:step"}).
		Call("clear").
		Set("count", 1).
		AssertSet("log", []string{"boot", "hydrate"})
}

func TestInstancesDoNotShareState(t *testing.T) {
	app := newApp(t)
	volttest.Test(t, app, "counter").Call("clear")
	volttest.Test(t, app, "counter").AssertSet("log", []string{"boot", "mount"})
}

func TestLockedState(t *testing.T) {
	volttest.Test(t, newApp(t), "counter", livewire.Params{"owner": 1}).
		Set("owner", 2).
		AssertStatus(500).
		AssertSet("owner", 1)
}

func TestRulesUpdatingAndRedirects(t *testing.T) {
	volttest.Test(t, newApp(t), "posts.create").
		Call("save").
		AssertHasErrors("title").
		AssertSee("The title field is required.").
		AssertNoRedirect().
		Set("title", "Hello World").
		AssertSee("hello-world").
		Call("save").
		AssertHasNoErrors().
		AssertSet("saved", true).
		AssertRedirect("/posts").
		Dispatch("reset-form").
		AssertSet("title", "")
}

func TestLazy(t *testing.T) {
	test := volttest.Test(t, newApp(t), "lazy").AssertSee("Waiting...").AssertSet("ready", false)
	html := test.HTML()
	start := strings.Index(html, "__lazyLoad(&#39;") + len("__lazyLoad(&#39;")
	end := strings.Index(html[start:], "&#39;")
	test.Call("__lazyLoad", html[start:start+end]).AssertSee("Ready").AssertSet("ready", true)
}

func TestConventionalViewAndFolderMounting(t *testing.T) {
	app := newApp(t)
	volttest.Test(t, app, "by-convention").AssertSee("Hello Volt")
	volttest.Test(t, app, "pages.contact").AssertSee("Contact us")
}

func TestRoutes(t *testing.T) {
	app := newApp(t)
	app.Get("/posts/create").AssertOK().AssertTitle("New post")
	app.Get("/about").AssertOK().AssertTitle("About").AssertSee("About us")
	volttest.Get(t, app, "/contact", "pages.contact")
}

func TestBadActionsPanicAtDefinition(t *testing.T) {
	for _, fn := range []any{"not a func", func() {}, func(int) {}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%T: want a panic", fn)
				}
			}()
			volt.Component("bad", struct{}{}, func(v *volt.Builder[struct{}]) { v.Action("x", fn) })
		}()
	}
}

func TestMakeVolt(t *testing.T) {
	dir := t.TempDir()
	app := newApp(t, laraveltest.Env(map[string]string{"APP_BASE_PATH": dir}))
	app.Command("make:volt posts.edit-form").AssertSuccessful()
	app.Command("make:volt --inline --test Counter").AssertSuccessful()
	app.Command("make:volt counter").AssertFailed()

	src := read(t, dir, "components/posts_edit_form.go")
	if !strings.Contains(src, `var PostsEditForm = volt.Component("posts.edit-form", PostsEditFormState{}`) {
		t.Fatalf("definition = %s", src)
	}
	read(t, dir, "resources/views/livewire/posts/edit-form.html")
	read(t, dir, "components/counter_test.go")
	if !strings.Contains(read(t, dir, "components/counter.go"), "v.Template(") {
		t.Fatal("inline component has no template")
	}
	list := read(t, dir, "components/components.go")
	if !strings.Contains(list, "PostsEditForm,") || !strings.Contains(list, "Counter,") {
		t.Fatalf("components.go = %s", list)
	}
}
