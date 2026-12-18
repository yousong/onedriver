package common

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// TestFatalRunsExitHooks verifies the mechanism behind "never leave the
// mount behind when exiting via log.Fatal()": zerolog closes the logger's
// writer (io.Closer) right before os.Exit(1) in Fatal(), and FatalWriter
// uses Close() to run the exit hooks. Runs in a subprocess because Fatal
// exits the process.
func TestFatalRunsExitHooks(t *testing.T) {
	if os.Getenv("ONEDRIVER_TEST_FATAL_CHILD") == "1" {
		RegisterExitHook(func() { _, _ = os.Stdout.WriteString("exit-hook-ran\n") })
		log.Logger = log.Output(FatalWriter{
			Writer: zerolog.ConsoleWriter{Out: os.Stdout},
		})
		log.Fatal().Msg("goodbye")
		// not reached: Fatal() must have called os.Exit(1)
		os.Stdout.WriteString("fatal-did-not-exit\n")
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestFatalRunsExitHooks")
	cmd.Env = append(os.Environ(), "ONEDRIVER_TEST_FATAL_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("child did not exit with an error status")
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Fatalf("expected exit status 1, got: %v (%s)", err, out)
	}
	if !strings.Contains(string(out), "exit-hook-ran") {
		t.Fatalf("exit hook was not run by log.Fatal(), output: %s", out)
	}
	if strings.Contains(string(out), "fatal-did-not-exit") {
		t.Fatal("log.Fatal() did not exit")
	}
}

func TestRunExitHooksOnce(t *testing.T) {
	// isolate from other tests: drain any hooks first
	RunExitHooks()

	var runs int
	RegisterExitHook(func() { runs++ })
	RunExitHooks()
	RunExitHooks()
	if runs != 1 {
		t.Fatalf("hook ran %d times, want 1", runs)
	}
}
