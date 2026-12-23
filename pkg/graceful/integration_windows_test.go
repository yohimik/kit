package graceful_test

import (
	"bytes"
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/yohimik/kit/pkg/graceful"
)

const (
	createNewConsole     = 0x00000010
	closeWindowMessage   = 0x0010
	consoleTestCompleted = "graceful console callbacks completed"
)

func TestEndToEndProcessSignals(t *testing.T) {
	switch mode := os.Getenv(childSignalKey); mode {
	case "interrupts", "close":
		testConsoleSignals(t, mode)
		fmt.Println(consoleTestCompleted)
	default:
		for _, scenario := range []string{"interrupts", "close"} {
			t.Run(scenario, func(t *testing.T) {
				// Give the child its own console even when the runner has none.
				output := runSignalChild(t, &syscall.SysProcAttr{CreationFlags: createNewConsole, HideWindow: true}, scenario)
				if !bytes.Contains(output, []byte(consoleTestCompleted)) {
					t.Fatalf("console exited before callbacks completed: %s", output)
				}
			})
		}
	}
}

func testConsoleSignals(t *testing.T, mode string) {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	// Ctrl+C is console-wide. Never broadcast or post WM_CLOSE to a shared console.
	var pid uint32
	count, _, err := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pid)), 1)
	if count != 1 || pid != uint32(os.Getpid()) {
		t.Fatalf("expected a private console, got %d processes and PID %d: %v", count, pid, err)
	}

	s := graceful.Subscribe(t.Context())
	defer s.Close()
	soft := make(chan struct{})
	hard := make(chan struct{})
	s.RegisterSoftHandler(func() { close(soft) })
	s.RegisterHardHandler(func() { close(hard) })
	peer := graceful.Subscribe(t.Context())
	peer.Close()

	if mode == "close" {
		window, _, err := kernel.NewProc("GetConsoleWindow").Call()
		if window == 0 {
			t.Fatalf("get private console window: %v", err)
		}
		post := syscall.NewLazyDLL("user32.dll").NewProc("PostMessageW")
		if ok, _, err := post.Call(window, closeWindowMessage, 0, 0); ok == 0 {
			t.Fatalf("close private console: %v", err)
		}
		waitForEvent(t, soft)
		waitForEvent(t, s.Terminate())
		waitForEvent(t, s.WatchSoftShutdown())
		checkPending(t, s.Interrupt(), s.WatchHardShutdown(), hard, peer.Terminate())
		s.Close()
	} else {
		// A console parent can pass down the ignore-Ctrl+C attribute.
		if ok, _, err := kernel.NewProc("SetConsoleCtrlHandler").Call(0, 0); ok == 0 {
			t.Fatalf("enable Ctrl+C: %v", err)
		}
		send := kernel.NewProc("GenerateConsoleCtrlEvent")
		if ok, _, err := send.Call(syscall.CTRL_C_EVENT, 0); ok == 0 {
			t.Fatalf("send Ctrl+C: %v", err)
		}
		waitForEvent(t, soft)
		waitForEvent(t, s.WatchSoftShutdown())
		waitForEvent(t, s.Interrupt())
		checkPending(t, s.Terminate(), s.WatchHardShutdown(), hard, peer.Interrupt())
		if ok, _, err := send.Call(syscall.CTRL_BREAK_EVENT, 0); ok == 0 {
			t.Fatalf("send Ctrl+Break: %v", err)
		}
		waitForEvent(t, hard)
		waitForEvent(t, s.WatchHardShutdown())
		checkPending(t, s.Terminate())
	}
	waitForEvent(t, s.Done())
	s.Wait()
}
