package common

import (
	"io"
	"sync"

	"github.com/rs/zerolog"
)

// Exit hooks give the filesystem a chance to clean itself up (most
// importantly unmounting) when onedriver is about to terminate itself via
// log.Fatal(). os.Exit() runs no deferred functions, so without this, a
// fatal error hit after the filesystem is mounted (e.g. a failed token
// renewal trying to reauthenticate non-interactively while serving) leaves a
// dead mount behind at the mountpoint ("Transport endpoint is not
// connected"), which is especially annoying when the mountpoint is a shared
// bind mount visible on the host, as it is inside a container.
//
// Two triggers run the hooks:
//
//  1. FatalWriter.Close(), which zerolog calls on the logger's writer right
//     before os.Exit(1) in Logger.Fatal() (zerolog >= v1.28), catching every
//     log.Fatal() call site in one place.
//  2. Explicit calls from signal handling / normal shutdown paths in main.
//
// Hooks run at most once each and are expected to be cheap and idempotent.

var (
	exitHooksMu sync.Mutex
	exitHooks   []func()
)

// RegisterExitHook registers fn to run just before the process exits
// through one of the cleanup-aware exit paths.
func RegisterExitHook(fn func()) {
	exitHooksMu.Lock()
	defer exitHooksMu.Unlock()
	exitHooks = append(exitHooks, fn)
}

// RunExitHooks runs and clears the registered exit hooks. It is safe to
// call multiple times; each hook runs at most once.
func RunExitHooks() {
	exitHooksMu.Lock()
	pending := exitHooks
	exitHooks = nil
	exitHooksMu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

// FatalWriter wraps an io.Writer (typically a zerolog.ConsoleWriter) and
// runs the exit hooks when zerolog closes it on its way out of
// Logger.Fatal(). Use it as the global logger's output:
//
//	log.Logger = log.Output(common.FatalWriter{Writer: ...})
//
// Note it must implement zerolog.LevelWriter itself: if it only implements
// io.Writer, zerolog wraps it in an adapter and the Fatal() exit function
// then type-asserts the *adapter* to io.Closer, missing this writer.
type FatalWriter struct {
	io.Writer
}

// WriteLevel implements zerolog.LevelWriter so that zerolog stores this
// writer unadapted as the logger's output, and passes the (already encoded)
// log event on to the wrapped writer.
func (w FatalWriter) WriteLevel(_ zerolog.Level, p []byte) (int, error) {
	return w.Write(p)
}

// Close runs the registered exit hooks. zerolog calls this on the logger's
// writer (if it is an io.Closer) immediately before os.Exit(1) in Fatal().
func (w FatalWriter) Close() error {
	RunExitHooks()
	return nil
}
