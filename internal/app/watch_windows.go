package app

import (
	"errors"
	"fmt"
	"os/user"
	"runtime"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// watchTask is the Windows scheduled task that opens the guild watch at logon,
// from the protected copy (protected.go). oldWatchTask is the one of the
// clients up to 0.17.0, which opened the copy in %LOCALAPPDATA% as
// administrator: it is removed as soon as the new one exists.
const (
	watchTask    = `GMKeep Leitura automatica`
	oldWatchTask = `GMKeep Vigia`
	watchMutex   = `Local\GMKeepClientWatch`
)

// taskTreeKey is where Windows lists the scheduled tasks by name.
const taskTreeKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\`

// enableWatchTask creates the logon task, elevated, so the watch opens
// without a UAC prompt at each logon. Needs administrator. Since 0.13.1 it
// goes through the Task Scheduler API and only when the task is missing:
// running schtasks.exe /Create /RL HIGHEST for a program in AppData at every
// start made Windows Defender remove it as a trojan (18/12/2026). The task
// always runs the protected copy, so an existing one needs no change.
func enableWatchTask(exe string) error {
	missing, old := !taskExists(watchTask), taskExists(oldWatchTask)
	if !missing && !old {
		return nil
	}
	return withTaskFolder(func(svc, folder *ole.IDispatch) error {
		if missing {
			if err := registerWatchTask(svc, folder, exe); err != nil {
				return err
			}
		}
		if old {
			return deleteTask(folder, oldWatchTask)
		}
		return nil
	})
}

// disableWatchTask removes the logon task, the old one too.
func disableWatchTask() error {
	var names []string
	for _, name := range []string{watchTask, oldWatchTask} {
		if taskExists(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return withTaskFolder(func(_, folder *ole.IDispatch) error {
		var errs []error
		for _, name := range names {
			errs = append(errs, deleteTask(folder, name))
		}
		return errors.Join(errs...)
	})
}

func deleteTask(folder *ole.IDispatch, name string) error {
	if _, err := oleutil.CallMethod(folder, "DeleteTask", name, 0); err != nil {
		return fmt.Errorf("task scheduler delete %s: %w", name, oleDetail(err))
	}
	return nil
}

// taskExists reads the task list in the registry.
func taskExists(name string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, taskTreeKey+name, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// Task Scheduler 2.0 constants (taskschd.h).
const (
	taskTriggerLogon          = 9
	taskActionExec            = 0
	taskRunLevelHighest       = 1
	taskLogonInteractiveToken = 3
	taskCreateOrUpdate        = 6
)

// withTaskFolder connects to the Task Scheduler on a thread of its own (COM
// needs one) and hands f the service and the root folder.
func withTaskFolder(f func(svc, folder *ole.IDispatch) error) error {
	done := make(chan error, 1)
	go func() {
		// The thread ends with the goroutine, COM state included.
		runtime.LockOSThread()
		done <- func() error {
			if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
				return fmt.Errorf("task scheduler: %w", err)
			}
			defer ole.CoUninitialize()
			unk, err := oleutil.CreateObject("Schedule.Service")
			if err != nil {
				return fmt.Errorf("task scheduler: %w", err)
			}
			defer unk.Release()
			svc, err := unk.QueryInterface(ole.IID_IDispatch)
			if err != nil {
				return err
			}
			defer svc.Release()
			if _, err := oleutil.CallMethod(svc, "Connect"); err != nil {
				return fmt.Errorf("task scheduler connect: %w", err)
			}
			folder, err := dispatch(oleutil.CallMethod(svc, "GetFolder", `\`))
			if err != nil {
				return err
			}
			defer folder.Release()
			return f(svc, folder)
		}()
	}()
	return <-done
}

// registerWatchTask builds the task: at the user's logon, highest run level,
// "<exe>" gmkeep://watch, with no time limit (schtasks.exe stopped it after
// 72 hours).
func registerWatchTask(svc, folder *ole.IDispatch, exe string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	def, err := dispatch(oleutil.CallMethod(svc, "NewTask", 0))
	if err != nil {
		return err
	}
	defer def.Release()
	steps := []func() error{
		func() error {
			p, err := dispatch(oleutil.GetProperty(def, "Principal"))
			if err != nil {
				return err
			}
			defer p.Release()
			return putAll(p, "RunLevel", taskRunLevelHighest)
		},
		func() error {
			s, err := dispatch(oleutil.GetProperty(def, "Settings"))
			if err != nil {
				return err
			}
			defer s.Release()
			return putAll(s, "DisallowStartIfOnBatteries", false, "StopIfGoingOnBatteries", false, "ExecutionTimeLimit", "PT0S")
		},
		func() error {
			ts, err := dispatch(oleutil.GetProperty(def, "Triggers"))
			if err != nil {
				return err
			}
			defer ts.Release()
			t, err := dispatch(oleutil.CallMethod(ts, "Create", taskTriggerLogon))
			if err != nil {
				return err
			}
			defer t.Release()
			return putAll(t, "UserId", u.Username)
		},
		func() error {
			as, err := dispatch(oleutil.GetProperty(def, "Actions"))
			if err != nil {
				return err
			}
			defer as.Release()
			a, err := dispatch(oleutil.CallMethod(as, "Create", taskActionExec))
			if err != nil {
				return err
			}
			defer a.Release()
			return putAll(a, "Path", exe, "Arguments", Scheme+"://watch")
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return fmt.Errorf("task scheduler: %w", err)
		}
	}
	// No user or password (VT_NULL): with an interactive token the task runs
	// as whoever logs on; an empty-string password made Windows refuse it
	// (0.13.1).
	res, err := oleutil.CallMethod(folder, "RegisterTaskDefinition", watchTask, def, taskCreateOrUpdate, nil, nil, taskLogonInteractiveToken)
	if err != nil {
		return fmt.Errorf("task scheduler register: %w", oleDetail(err))
	}
	res.Clear()
	return nil
}

// oleDetail adds the HRESULT that go-ole leaves out of its message.
func oleDetail(err error) error {
	var oe *ole.OleError
	if errors.As(err, &oe) {
		if ex, ok := oe.SubError().(ole.EXCEPINFO); ok {
			return fmt.Errorf("%w (scode 0x%08x)", err, uint32(ex.SCODE()))
		}
		return fmt.Errorf("%w (hresult 0x%08x)", err, uint32(oe.Code()))
	}
	return err
}

// dispatch takes the IDispatch out of a call result.
func dispatch(v *ole.VARIANT, err error) (*ole.IDispatch, error) {
	if err != nil {
		return nil, err
	}
	d := v.ToIDispatch()
	if d == nil {
		return nil, errors.New("task scheduler: empty answer")
	}
	return d, nil
}

// putAll sets name/value pairs on d.
func putAll(d *ole.IDispatch, kv ...any) error {
	for i := 0; i+1 < len(kv); i += 2 {
		if _, err := oleutil.PutProperty(d, kv[i].(string), kv[i+1]); err != nil {
			return fmt.Errorf("%s: %w", kv[i], err)
		}
	}
	return nil
}

// acquireWatch takes a per-user named mutex so only one watch runs; readings
// have their own.
func acquireWatch() (release func(), ok bool) {
	name, _ := windows.UTF16PtrFromString(watchMutex)
	h, err := windows.CreateMutex(nil, true, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) && h != 0 {
			windows.CloseHandle(h)
		}
		return func() {}, false
	}
	return func() {
		windows.ReleaseMutex(h)
		windows.CloseHandle(h)
	}, true
}
