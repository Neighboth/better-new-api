package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// This protocol is streamed over the worker's stdout after its bounded result.
// The parent treats every entry as untrusted, including a compromised worker.
type sandboxSnapshotEntry struct {
	Kind string `json:"kind"`
	Path string `json:"path,omitempty"`
	Link string `json:"link,omitempty"`
	Size int64  `json:"size,omitempty"`
	Exec bool   `json:"exec,omitempty"`
}

func sandboxLocalFilename(name string) bool {
	return len(name) <= 4096 && filepath.IsLocal(name) && name != "." &&
		!strings.ContainsAny(name, "\\:\x00") && filepath.ToSlash(filepath.Clean(name)) == name && strings.Count(name, "/") < 64
}

func sandboxRelativeLink(name, target string) (string, error) {
	if strings.HasPrefix(target, "/workspace/") {
		var err error
		target, err = filepath.Rel(filepath.Dir(name), filepath.FromSlash(strings.TrimPrefix(target, "/workspace/")))
		if err != nil {
			return "", err
		}
	}
	if target == "" || len(target) > 4096 || strings.ContainsAny(target, "\\:\x00") || filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(name), target)) {
		return "", errors.New("sandbox workspace links are not permitted outside the workspace")
	}
	return target, nil
}

// Open parent components without following even contained directory links.
func sandboxFileParent(root *os.Root, name string, create bool) (*os.Root, string, error) {
	if !sandboxLocalFilename(name) {
		return nil, "", errors.New("invalid sandbox filename")
	}
	parent, err := root.OpenRoot(".")
	if err != nil {
		return nil, "", err
	}
	parts := strings.Split(name, "/")
	for _, part := range parts[:len(parts)-1] {
		info, statErr := parent.Lstat(part)
		if errors.Is(statErr, os.ErrNotExist) && create {
			statErr = parent.Mkdir(part, 0o700)
			if statErr == nil {
				info, statErr = parent.Lstat(part)
			}
		}
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			parent.Close()
			return nil, "", errors.New("sandbox directory link or invalid parent")
		}
		next, openErr := parent.OpenRoot(part)
		parent.Close()
		if openErr != nil {
			return nil, "", openErr
		}
		parent = next
	}
	return parent, parts[len(parts)-1], nil
}

func materializeSandboxFiles(root *os.Root, files map[string]string, maxBytes int64) error {
	if len(files) > maxSandboxWorkspaceEntries {
		return ErrSandboxWorkspaceFull
	}
	used, err := sandboxWorkspaceSize(root, ".")
	if err != nil || used > maxBytes {
		return errors.Join(ErrSandboxWorkspaceFull, err)
	}
	for name, content := range files {
		parent, base, err := sandboxFileParent(root, name, true)
		if err != nil {
			return err
		}
		var replaced int64
		if info, err := parent.Lstat(base); err == nil {
			if !info.Mode().IsRegular() {
				parent.Close()
				return errors.New("sandbox artifact cannot replace a link or directory")
			}
			replaced = info.Size()
		} else if !errors.Is(err, os.ErrNotExist) {
			parent.Close()
			return err
		}
		if int64(len(content)) > maxBytes || used-replaced > maxBytes-int64(len(content)) {
			parent.Close()
			return ErrSandboxWorkspaceFull
		}
		temp := ".artifact-" + common.GetUUID()
		f, err := parent.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = io.WriteString(f, content)
			err = errors.Join(err, f.Close())
		}
		if err == nil {
			err = parent.Rename(temp, base)
		}
		_ = parent.Remove(temp)
		parent.Close()
		if err != nil {
			return err
		}
		used += int64(len(content)) - replaced
	}
	return nil
}

func writeSandboxSnapshot(root *os.Root, output io.Writer, maxBytes int64) error {
	var total int64
	var count int
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if depth > 64 {
			return ErrSandboxWorkspaceFull
		}
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		entries, err := f.ReadDir(maxSandboxWorkspaceEntries + 1)
		f.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, entry := range entries {
			count++
			name := filepath.ToSlash(filepath.Join(dir, entry.Name()))
			if count > maxSandboxWorkspaceEntries || !sandboxLocalFilename(name) {
				return ErrSandboxWorkspaceFull
			}
			info, err := root.Lstat(name)
			if err != nil {
				return err
			}
			meta := sandboxSnapshotEntry{Kind: "file", Path: name}
			switch {
			case info.IsDir():
				meta.Kind = "directory"
			case info.Mode()&os.ModeSymlink != 0:
				meta.Kind = "link"
				link, err := root.Readlink(name)
				if err != nil {
					return err
				}
				meta.Link, err = sandboxRelativeLink(name, link)
				if err != nil {
					return err
				}
				meta.Size = int64(len(meta.Link))
			case info.Mode().IsRegular():
				meta.Size = info.Size()
				meta.Exec = info.Mode().Perm()&0o100 != 0
			default:
				return errors.New("sandbox snapshot contains a special file")
			}
			if meta.Size < 0 || meta.Size > maxBytes-total {
				return ErrSandboxWorkspaceFull
			}
			total += meta.Size
			data, err := common.Marshal(meta)
			if err != nil {
				return err
			}
			if err := writeSandboxBrokerFrame(output, data); err != nil {
				return err
			}
			if meta.Kind == "directory" {
				if err := walk(name, depth+1); err != nil {
					return err
				}
			} else if meta.Kind == "file" {
				f, err := root.Open(name)
				if err != nil {
					return err
				}
				opened, err := f.Stat()
				if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
					f.Close()
					return errors.New("sandbox snapshot changed during export")
				}
				_, copyErr := io.CopyN(output, f, meta.Size)
				f.Close()
				if copyErr != nil {
					return copyErr
				}
			}
		}
		return nil
	}
	if err := walk(".", 0); err != nil {
		return err
	}
	return writeSandboxBrokerFrame(output, []byte(`{"kind":"end"}`))
}

func readSandboxSnapshot(input io.Reader, root *os.Root, maxBytes int64) error {
	var total int64
	for count := 0; count <= maxSandboxWorkspaceEntries; count++ {
		// A file's bytes follow the metadata; bound that record before allocating.
		data, err := readSandboxFrame(input, 16*1024)
		if err != nil {
			return err
		}
		var meta sandboxSnapshotEntry
		if err := common.Unmarshal(data, &meta); err != nil {
			return err
		}
		if (meta.Kind == "end" && (meta.Path != "" || meta.Link != "" || meta.Size != 0 || meta.Exec)) ||
			(meta.Kind == "directory" && (meta.Size != 0 || meta.Link != "" || meta.Exec)) ||
			(meta.Kind == "file" && meta.Link != "") || (meta.Kind == "link" && meta.Exec) {
			return errors.New("invalid sandbox snapshot metadata")
		}
		if meta.Kind == "end" {
			return nil
		}
		if count == maxSandboxWorkspaceEntries || meta.Size < 0 || meta.Size > maxBytes-total {
			return ErrSandboxWorkspaceFull
		}
		total += meta.Size
		parent, base, err := sandboxFileParent(root, meta.Path, false)
		if err != nil {
			return err
		}
		switch meta.Kind {
		case "directory":
			err = parent.Mkdir(base, 0o700)
		case "link":
			var link string
			link, err = sandboxRelativeLink(meta.Path, meta.Link)
			if err == nil && int64(len(link)) != meta.Size {
				err = errors.New("invalid sandbox link size")
			}
			if err == nil {
				err = parent.Symlink(link, base)
			}
		case "file":
			mode := os.FileMode(0o600)
			if meta.Exec {
				mode |= 0o100
			}
			var file *os.File
			file, err = parent.OpenFile(base, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err == nil {
				_, err = io.CopyN(file, input, meta.Size)
				err = errors.Join(err, file.Close())
			}
		default:
			err = errors.New("invalid sandbox snapshot entry")
		}
		parent.Close()
		if err != nil {
			return err
		}
	}
	return ErrSandboxWorkspaceFull
}
