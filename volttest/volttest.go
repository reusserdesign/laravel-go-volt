// Package volttest tests Volt components, as Volt::test() does. A Volt
// component is a Livewire component, so the returned Testable has every
// step and assertion of livewiretest:
//
//	volttest.Test(t, tests.New(t), "counter").
//		Call("increment").
//		AssertSee("1")
package volttest

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	livewire "github.com/reusserdesign/laravel-go-livewire"
	"github.com/reusserdesign/laravel-go-livewire/livewiretest"
)

// Testable is a mounted Volt component under test.
type Testable = livewiretest.Testable

// Test mounts the Volt component registered as name with params.
func Test(t testing.TB, client *laraveltest.Client, name string, params ...livewire.Params) *Testable {
	t.Helper()

	return livewiretest.Test(t, client, name, params...)
}

// Get requests a full-page Volt component's route, as
// $this->get(...)->assertSeeVolt() does, and fails the test unless the
// page renders the component registered as name.
func Get(t testing.TB, client *laraveltest.Client, path, name string) *laraveltest.Client {
	t.Helper()
	res := client.Get(path).AssertOK()
	if !strings.Contains(res.Body, `wire:name="`+name+`"`) {
		t.Errorf("volttest: %s doesn't render the %s component", path, name)
	}

	return client
}
