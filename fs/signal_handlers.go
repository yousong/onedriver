package fs

import (
	"os"
	"strings"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/rs/zerolog/log"
)

// Cleanup unmounts the filesystem served by server at mountpoint. It is
// best-effort, idempotent and safe to call from an exit hook, and exists so
// that no exit path of onedriver leaves its own mount dangling at the
// mountpoint (a dead mount reads as "transport endpoint is not connected",
// which is especially annoying when the mountpoint is a shared bind mount
// propagated to the host, as it is inside a container).
//
// It only ever touches the mountpoint onedriver itself mounted, never any
// other preexisting filesystem set up by other parties.
func Cleanup(server *fuse.Server, mountpoint string) {
	if err := server.Unmount(); err != nil {
		// go-fuse already tried umount(2) (DirectMount) and fusermount3;
		// retry directly in case its fallback was unavailable (no
		// fusermount3 in e.g. minimal containers) and then lazily, which
		// succeeds even on a busy mount and also propagates to peers of
		// shared mounts.
		log.Error().Err(err).Msg("Failed to unmount filesystem cleanly, trying umount(2) directly.")
		if err := syscall.Unmount(mountpoint, 0); err != nil {
			log.Error().Err(err).Msg("Direct umount failed, trying lazy unmount.")
			if err := syscall.Unmount(mountpoint, syscall.MNT_DETACH); err != nil {
				log.Error().Err(err).Msg("Lazy unmount failed. Run \"fusermount3 -uz " +
					mountpoint + "\" to unmount.")
			}
		}
	}
}

// UnmountHandler should be used as goroutine that will handle sigint then
// exit gracefully
func UnmountHandler(signal <-chan os.Signal, server *fuse.Server, mountpoint string) {
	sig := <-signal // block until signal
	log.Info().Str("signal", strings.ToUpper(sig.String())).
		Msg("Signal received, unmounting filesystem.")

	Cleanup(server, mountpoint)

	os.Exit(128)
}
