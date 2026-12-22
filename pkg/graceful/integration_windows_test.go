package graceful_test

import (
	"os"
	"syscall"
	"testing"

	"github.com/yohimik/kit/pkg/graceful"
)

func TestEndToEndProcessSignals(t *testing.T) {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	if console, _, _ := kernel.NewProc("GetConsoleCP").Call(); console == 0 {
		t.Skip("Ctrl+Break needs an attached Windows console")
	}
	if os.Getenv(childSignalKey) != "listen" {
		runSignalChild(t, &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP})
		return
	}

	// Target only the child process group, never the parent's console group.
	send := kernel.NewProc("GenerateConsoleCtrlEvent")
	s := graceful.Subscribe(t.Context())
	defer s.Close()
	soft := make(chan struct{})
	hard := make(chan struct{})
	s.RegisterSoftHandler(func() { close(soft) })
	s.RegisterHardHandler(func() { close(hard) })
	for _, stage := range []<-chan struct{}{soft, hard} {
		if ok, _, err := send.Call(syscall.CTRL_BREAK_EVENT, uintptr(os.Getpid())); ok == 0 {
			t.Fatalf("send Ctrl+Break to test process: %v", err)
		}
		waitForEvent(t, stage)
		waitForEvent(t, s.Interrupt())
		checkPending(t, s.Terminate())
	}
	waitForEvent(t, s.Done())
}
