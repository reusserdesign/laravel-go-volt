package volt_test

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	volt "github.com/reusserdesign/laravel-go-volt"
)

type CounterState struct {
	Count int      `json:"count"`
	Step  int      `json:"step"`
	Log   []string `json:"log"`
	Owner int      `json:"owner" wire:",locked"`
}

var Counter = volt.Component("counter", CounterState{Step: 1, Log: []string{}}, func(v *volt.Builder[CounterState]) {
	v.Mount(func(c *volt.Ctx[CounterState], params livewire.Params) error {
		if params.Has("start") {
			c.State.Count = params.Int("start")
		}
		c.State.Log = append(c.State.Log, "mount")

		return nil
	})
	v.Boot(func(c *volt.Ctx[CounterState]) error { c.State.Log = append(c.State.Log, "boot"); return nil })
	v.Hydrate(func(c *volt.Ctx[CounterState]) error { c.State.Log = append(c.State.Log, "hydrate"); return nil })
	v.Action("increment", func(c *volt.Ctx[CounterState]) {
		c.State.Count += c.State.Step
	})
	v.Action("add", func(ctx context.Context, c *volt.Ctx[CounterState], n int) (int, error) {
		if ctx == nil {
			return 0, errors.New("no context")
		}
		if n < 0 {
			return 0, errors.New("negative")
		}
		c.State.Count += n
		c.Dispatch("added", livewire.Params{"count": c.State.Count})

		return c.State.Count, nil
	})
	v.Action("clear", func(c *volt.Ctx[CounterState]) { c.State.Log = []string{} })
	v.Computed("double", func(c *volt.Ctx[CounterState]) any { return c.State.Count * 2 })
	v.With(func(c *volt.Ctx[CounterState]) map[string]any { return map[string]any{"label": "Counter"} })
	v.Updated(func(c *volt.Ctx[CounterState], path string, value any) error {
		c.State.Log = append(c.State.Log, "updated:"+path)

		return nil
	}, "step")
	v.Template(`<div><h1>{{.label}}: {{.count}}</h1><p>Double: {{.double}}</p><button wire:click="increment">+</button></div>`)
})

type PostState struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
	Saved bool   `json:"saved"`
}

var CreatePost = volt.Component("posts.create", PostState{}, func(v *volt.Builder[PostState]) {
	v.Rules(func(s *PostState) validation.Rules {
		return validation.For(s, rule.Field(&s.Title, rule.Required, rule.Min(3)))
	})
	v.Updating(func(c *volt.Ctx[PostState], path string, value any) error {
		title, _ := value.(string)
		c.State.Slug = strings.ToLower(strings.ReplaceAll(title, " ", "-"))

		return nil
	}, "title")
	v.Action("save", func(ctx context.Context, c *volt.Ctx[PostState]) error {
		if err := c.Validate(ctx); err != nil {
			return err
		}
		c.State.Saved = true
		c.Redirect("/posts")

		return nil
	})
	v.On("reset-form", "reset")
	v.Action("reset", func(c *volt.Ctx[PostState]) { *c.State = PostState{} })
	v.Layout("layouts.app")
	v.TitleFunc(func(c *volt.Ctx[PostState]) string { return "New post" })
	v.View("volt.create-post")
})

var Lazy = volt.Component("lazy", struct {
	Ready bool `json:"ready"`
}{}, func(v *volt.Builder[struct {
	Ready bool `json:"ready"`
}]) {
	v.Lazy()
	v.Placeholder(`<div>Waiting...</div>`)
	v.Mount(func(c *volt.Ctx[struct {
		Ready bool `json:"ready"`
	}], _ livewire.Params) error {
		c.State.Ready = true

		return nil
	})
	v.Template(`<div>{{if .ready}}Ready{{end}}</div>`)
})

// ByConvention has no template, so it renders livewire.by-convention.
var ByConvention = volt.Component("by-convention", struct {
	Name string `json:"name"`
}{Name: "Volt"}, nil)

var About = volt.Component("pages.about", struct{}{}, func(v *volt.Builder[struct{}]) {
	v.Title("About")
	v.Template(`<section>About us</section>`)
})
