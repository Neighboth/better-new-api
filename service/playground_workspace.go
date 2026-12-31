package service

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// Persistent workspaces are never mounted into a running untrusted process.
// Serialize snapshots, uploads, downloads and deletion for the same account/chat.
var sandboxWorkspaceLocks = struct {
	sync.Mutex
	entries map[string]*sandboxWorkspaceLock
}{entries: make(map[string]*sandboxWorkspaceLock)}

type sandboxWorkspaceLock struct {
	gate chan struct{}
	refs int
}

func LockSandboxWorkspace(ctx context.Context, path string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil || path == "" {
		return nil, ErrSandboxWorkspaceUnavailable
	}
	sandboxWorkspaceLocks.Lock()
	entry := sandboxWorkspaceLocks.entries[abs]
	if entry == nil {
		entry = &sandboxWorkspaceLock{gate: make(chan struct{}, 1)}
		sandboxWorkspaceLocks.entries[abs] = entry
	}
	entry.refs++
	sandboxWorkspaceLocks.Unlock()
	drop := func() {
		sandboxWorkspaceLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(sandboxWorkspaceLocks.entries, abs)
		}
		sandboxWorkspaceLocks.Unlock()
	}
	select {
	case entry.gate <- struct{}{}:
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
	unlockFile, err := lockSandboxWorkspaceFile(ctx, abs)
	if err != nil {
		<-entry.gate
		drop()
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			unlockFile()
			<-entry.gate
			drop()
		})
	}, nil
}

// OpenSandboxWorkspace refuses linked directory components and confines all later
// operations to directory handles. Do not use the upload-storage auto-repair path:
// a workspace contains untrusted names and must not trigger relocation/recovery.
func OpenSandboxWorkspace(path string, create bool) (*os.Root, error) {
	if strings.TrimSpace(path) == "" {
		return nil, ErrSandboxWorkspaceUnavailable
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(abs)
	root, err := os.OpenRoot(volume + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(abs[len(volume):], string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		info, statErr := root.Lstat(part)
		if errors.Is(statErr, os.ErrNotExist) && create {
			statErr = root.Mkdir(part, 0o700)
			if statErr == nil || errors.Is(statErr, os.ErrExist) {
				info, statErr = root.Lstat(part)
			}
		}
		if statErr != nil {
			root.Close()
			return nil, statErr
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			root.Close()
			return nil, errors.New("workspace directory links and special files are not permitted")
		}
		next, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

// ReadSandboxWorkspaceFile checks the actual stream, not a caller supplied size.
func ReadSandboxWorkspaceFile(path, name string, maxBytes int64) ([]byte, error) {
	if maxBytes < 0 || maxBytes == math.MaxInt64 || !filepath.IsLocal(name) {
		return nil, errors.New("invalid workspace read limit or filename")
	}
	root, err := OpenSandboxWorkspace(path, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("workspace file is unavailable")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() > maxBytes {
		return nil, errors.New("workspace file is unavailable or exceeds the download limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrSandboxWorkspaceFull
	}
	return data, nil
}

// WriteSandboxWorkspaceFile publishes an upload by rename, never by truncating a
// user-controlled link/hardlink. Count existing bytes fail-closed under the lock.
func WriteSandboxWorkspaceFile(path, name string, data []byte, maxBytes int64) error {
	root, err := OpenSandboxWorkspace(path, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if filepath.Base(name) != name || name == "." || name == "" {
		return errors.New("invalid workspace filename")
	}
	var replaced int64
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("workspace file links and special files are not permitted")
		}
		replaced = info.Size()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	used, err := sandboxWorkspaceSize(root, ".")
	if err != nil {
		return err
	}
	if int64(len(data)) > maxBytes || used-replaced > maxBytes-int64(len(data)) {
		return ErrSandboxWorkspaceFull
	}
	temp := ".upload-" + common.GetUUID()
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return root.Rename(temp, name)
}

func sandboxWorkspaceSize(root *os.Root, dir string) (int64, error) {
	var count int
	return sandboxWorkspaceTreeSize(root, dir, &count, 0)
}

const maxSandboxWorkspaceEntries = 20000

func sandboxWorkspaceTreeSize(root *os.Root, dir string, count *int, depth int) (int64, error) {
	if depth > 64 {
		return 0, errors.New("workspace directory depth limit exceeded")
	}
	f, err := root.Open(dir)
	if err != nil {
		return 0, err
	}
	entries, err := f.ReadDir(maxSandboxWorkspaceEntries + 1)
	f.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		*count += 1
		if *count > maxSandboxWorkspaceEntries {
			return 0, errors.New("workspace file count limit exceeded")
		}
		rel := filepath.Join(dir, entry.Name())
		info, err := root.Lstat(rel)
		if err != nil {
			return 0, err
		}
		if info.IsDir() {
			size, err := sandboxWorkspaceTreeSize(root, rel, count, depth+1)
			if err != nil {
				return 0, err
			}
			if size > math.MaxInt64-total {
				return 0, ErrSandboxWorkspaceFull
			}
			total += size
		} else if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			if info.Size() < 0 || info.Size() > math.MaxInt64-total {
				return 0, ErrSandboxWorkspaceFull
			}
			total += info.Size()
		} else {
			return 0, errors.New("workspace contains a special file")
		}
	}
	return total, nil
}

// RemoveSandboxWorkspace must be called under LockSandboxWorkspace. Removal is
// relative to the trusted parent handle and never traverses a workspace link.
func RemoveSandboxWorkspace(path string) error {
	if path == "" {
		return ErrSandboxWorkspaceUnavailable
	}
	parent, err := OpenSandboxWorkspace(filepath.Dir(path), false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.RemoveAll(filepath.Base(path))
}
