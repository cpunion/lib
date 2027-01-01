//go:build llgo

package py_test

import (
	"os"
	"runtime"
	"sync"
	"testing"

	"github.com/goplus/lib/c"
	"github.com/goplus/lib/py"
	pymath "github.com/goplus/lib/py/math"
)

func TestMain(m *testing.M) {
	// py's package init calls Py_Initialize on the main OS thread, leaving the
	// main thread holding the CPython GIL. Release the GIL while testing.M runs
	// test goroutines across worker OS threads, then restore it before exit.
	runtime.LockOSThread()
	py.EnsureInit()
	if py.GILStateCheck() == 0 {
		panic("py_test.TestMain: expected main thread to hold CPython GIL")
	}
	tstate := py.EvalSaveThread()
	code := m.Run()
	py.EvalRestoreThread(tstate)
	runtime.UnlockOSThread()
	os.Exit(code)
}

func withGIL(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	gil := py.GILStateEnsure()
	defer py.GILStateRelease(gil)
	fn()
}

func TestNativeSetConstructor(t *testing.T) {
	withGIL(func() {
		py.Initialize()
		set := py.NewSet(nil)
		if set == nil {
			t.Fatal("PySet_New returned nil for an empty set")
		}
		defer set.DecRef()
		if got := set.SetLen(); got != 0 {
			t.Fatalf("empty set length = %d, want 0", got)
		}
		value := py.Long(42)
		if value == nil {
			t.Fatal("PyLong_FromLong returned nil")
		}
		defer value.DecRef()
		if set.SetAdd(value) != 0 || set.SetLen() != 1 || set.SetContains(value) != 1 {
			t.Fatal("native set did not retain its inserted value")
		}
	})
}

func TestModuleCall(t *testing.T) {
	withGIL(func() {
		if pymath.Pi == nil {
			t.Fatal("py/math.Pi is nil")
		}
		if got := pymath.Pi.Float64(); got < 3.14159 || got > 3.14160 {
			t.Fatalf("py/math.Pi = %v, want ~3.14159265", got)
		}
		arg := py.Float(9)
		defer arg.DecRef()
		res := pymath.Sqrt(arg)
		if res == nil {
			t.Fatal("py/math.Sqrt returned nil")
		}
		defer res.DecRef()
		if got := res.Float64(); got != 3 {
			t.Fatalf("py/math.Sqrt(9) = %v, want 3", got)
		}
	})
}

func TestConcurrentGILCalls(t *testing.T) {
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			withGIL(func() {
				if py.GILStateCheck() == 0 {
					errs <- "GILStateCheck returned 0 while holding GIL"
					return
				}
				set := py.NewSet(nil)
				if set == nil {
					errs <- "PySet_New returned nil"
					return
				}
				defer set.DecRef()
				v := py.Long(c.Long(id))
				if v == nil {
					errs <- "PyLong_FromLong returned nil"
					return
				}
				defer v.DecRef()
				if set.SetAdd(v) != 0 || set.SetContains(v) != 1 || set.SetLen() != 1 {
					errs <- "set operations failed under concurrent GIL acquisition"
				}
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
}
