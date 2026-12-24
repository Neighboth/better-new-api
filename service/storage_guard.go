package service

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// storageProbe is a seam for the OS permission boundary in tests; production
// uses probeWritableStorageDir.
var storageProbe = probeWritableStorageDir

// storageRepairMu serializes directory preparation and repair so concurrent
// uploads never race while an unwritable directory is moved aside.
var storageRepairMu sync.Mutex

// EnsureWritableStorageDir creates dir when missing and verifies that the
// runtime user can create, write and remove a file there.
//
// When an existing directory under uploads/ is not writable (for example a
// directory or user folder created by an older container that ran as another
// user), the unwritable entry is renamed aside next to itself and a fresh
// directory is created. No data is deleted and no permission is widened: the
// old directory is preserved and its readable files are copied into the fresh
// tree in the background so public URLs keep resolving. This repair is only
// attempted when the parent directory is writable; otherwise the original
// error is returned unchanged.
func EnsureWritableStorageDir(dir string) error {
	storageRepairMu.Lock()
	defer storageRepairMu.Unlock()
	err := ensureWritableStorageDirLocked(dir, 0)
	if err != nil {
		common.SysError(fmt.Sprintf("storage: %s is not writable (uid=%d gid=%d): %v", filepath.Clean(dir), os.Getuid(), os.Getgid(), err))
	}
	return err
}

func ensureWritableStorageDirLocked(dir string, depth int) error {
	clean := filepath.Clean(dir)
	if err := os.MkdirAll(clean, 0o755); err != nil {
		if depth > 4 || !canRepairUploadsPath(clean) {
			return err
		}
		if info, statErr := os.Lstat(clean); statErr == nil && !info.IsDir() {
			// Never rename a non-directory entry occupying the uploads root
			// itself; preflight must report it instead of replacing the path.
			if clean == "uploads" {
				return err
			}
			return replaceBlockingStorageFile(clean, err)
		}
		if parentErr := ensureWritableStorageDirLocked(filepath.Dir(clean), depth+1); parentErr != nil {
			return err
		}
		return ensureWritableStorageDirLocked(clean, depth+1)
	}

	probeErr := storageProbe(clean)
	if probeErr == nil {
		return nil
	}
	if !isStoragePermissionFailure(probeErr) || depth > 4 || !canRepairUploadsPath(clean) {
		return probeErr
	}
	parent := filepath.Dir(clean)
	if parentErr := ensureWritableStorageDirLocked(parent, depth+1); parentErr != nil {
		return probeErr
	}
	return repairUnwritableStorageDir(clean, probeErr)
}

// replaceBlockingStorageFile moves a non-directory entry that occupies a
// required directory path aside (never deleting it) and creates the directory.
func replaceBlockingStorageFile(path string, originalErr error) error {
	stale, err := moveStoragePathAside(path)
	if err != nil {
		return originalErr
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		if stale != "" {
			_ = os.Rename(stale, path)
		}
		return err
	}
	common.SysLog(fmt.Sprintf("storage: %s was a file; preserved it at %s and created the directory", path, stale))
	return storageProbe(path)
}

// repairUnwritableStorageDir preserves the unwritable directory and rebuilds a
// writable one at the same path. If rebuilding or probing fails, the original
// directory is restored so the path never silently disappears.
func repairUnwritableStorageDir(path string, probeErr error) error {
	stale, err := moveStoragePathAside(path)
	if err != nil {
		return probeErr
	}
	if stale == "" {
		// Something else removed the entry; just prepare the directory again.
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		return storageProbe(path)
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		_ = os.Rename(stale, path)
		return fmt.Errorf("%w (restored original path: %v)", probeErr, err)
	}
	if err := storageProbe(path); err != nil {
		_ = os.Remove(path)
		_ = os.Rename(stale, path)
		return err
	}
	common.SysLog(fmt.Sprintf("storage: %s was not writable; preserved it at %s and created a fresh directory", path, stale))
	go restoreStorageTree(stale, path)
	return nil
}

// canRepairUploadsPath keeps repairs inside or at the uploads tree. The
// uploads root itself may be preserved aside when the working directory (for
// example /data) is writable but uploads was created by another user; if the
// parent is not writable, or uploads is a separate mount that cannot be
// renamed, the original error is returned unchanged. The working directory
// itself is never renamed.
func canRepairUploadsPath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(clean) {
		return false
	}
	parts := strings.Split(clean, "/")
	return parts[0] == "uploads"
}

func isStoragePermissionFailure(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.EPERM)
}

// probeWritableStorageDir checks the create/write/close/remove sequence that
// upload writers rely on. It intentionally does not require rename: watermark,
// Studio reference and video asset writers publish with O_EXCL and some
// otherwise writable bind mounts do not support rename.
func probeWritableStorageDir(dir string) error {
	f, err := os.CreateTemp(dir, ".write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.Write([]byte("uploads storage probe")); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("remove probe: %w", err)
	}
	return nil
}

// moveStoragePathAside renames path to a unique sibling name and returns it.
func moveStoragePathAside(path string) (string, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	base := path + ".stale-" + time.Now().UTC().Format("20060102T150405Z")
	candidate := base
	for i := 1; i < 1000; i++ {
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			break
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.Rename(path, candidate); err != nil {
		return "", err
	}
	return candidate, nil
}

// restoreStorageTree copies readable regular files from a preserved directory
// into its replacement without overwriting newly written files. The preserved
// directory is intentionally never deleted.
func restoreStorageTree(stale, dir string) {
	restored, skipped, failed := 0, 0, 0
	_ = filepath.WalkDir(stale, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			failed++
			return nil
		}
		rel, relErr := filepath.Rel(stale, path)
		if relErr != nil || rel == "." {
			return nil
		}
		target := filepath.Join(dir, rel)
		if entry.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				failed++
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if _, err := os.Lstat(target); err == nil {
			skipped++
			return nil
		}
		if err := os.Link(path, target); err == nil {
			restored++
			return nil
		}
		if err := copyStorageFile(path, target); err != nil {
			failed++
		} else {
			restored++
		}
		return nil
	})
	common.SysLog(fmt.Sprintf("storage: restored %d files from %s to %s (%d already present, %d unreadable)", restored, stale, dir, skipped, failed))
}

func copyStorageFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("source is not a regular file")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		return errors.Join(copyErr, closeErr)
	}
	return nil
}
