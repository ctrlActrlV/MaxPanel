package hosting

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type item struct {
	Name string `json:"name"`
	Dir  bool   `json:"directory"`
	Size int64  `json:"size"`
}

func safePath(name string) bool {
	return len(name) < 1024 && utf8.ValidString(name) && fs.ValidPath(name) && !strings.ContainsAny(name, "\\\x00\r\n")
}
func regular(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("choose a regular file")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	actual, e := f.Stat()
	if e != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		f.Close()
		return nil, errors.New("file changed during open")
	}
	return f, nil
}
func put(root *os.Root, name string, in io.Reader, limit int64, overwrite bool) error {
	mode := os.FileMode(0640)
	if info, e := root.Lstat(name); e == nil {
		if !info.Mode().IsRegular() || !overwrite {
			return errors.New("file already exists. Choose replace to overwrite it")
		}
		// Replacing a private file must never grant additional read access.
		mode &= info.Mode().Perm()
	} else if !os.IsNotExist(e) {
		return e
	}
	tmp := path.Join(path.Dir(name), ".mp-"+random(8))
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	n, e := io.Copy(f, io.LimitReader(in, limit+1))
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if n != limit {
		return errors.New("upload was interrupted or has an incorrect size")
	}
	if !overwrite {
		return root.Link(tmp, name)
	}
	return root.Rename(tmp, name)
}
func unpack(root *os.Root, name string, overwrite bool) error {
	f, err := regular(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() > 32<<20 {
		return errors.New("ZIP archive exceeds 32 MiB")
	}
	z, e := zip.NewReader(f, st.Size())
	if e != nil {
		return errors.New("invalid ZIP archive")
	}
	if len(z.File) > 10000 {
		return errors.New("at most 10,000 entries per archive")
	}
	seen := make(map[string]bool, len(z.File))
	var total uint64
	for _, entry := range z.File {
		n := strings.TrimSuffix(entry.Name, "/")
		if !safePath(n) || n == "." || (!entry.Mode().IsRegular() && !entry.Mode().IsDir()) {
			return errors.New("archive must contain only relative paths and regular files")
		}
		if entry.UncompressedSize64 > 64<<20 {
			return errors.New("archive entry too large")
		}
		total += entry.UncompressedSize64
		if total > 192<<20 {
			return errors.New("archive exceeds 192 MiB expanded")
		}
		dest := path.Join(path.Dir(name), n)
		if seen[dest] {
			return errors.New("duplicate archive path")
		}
		seen[dest] = true
		if dest == name {
			return errors.New("archive cannot replace itself")
		}
		if !overwrite {
			if _, err := root.Lstat(dest); err == nil && !entry.Mode().IsDir() {
				return fmt.Errorf("%s already exists", dest)
			}
		}
	}
	for _, entry := range z.File {
		dest := path.Join(path.Dir(name), entry.Name)
		dir := path.Dir(dest)
		if entry.Mode().IsDir() {
			dir = dest
		}
		if dir != "." {
			if err := root.MkdirAll(dir, 0750); err != nil {
				return err
			}
		}
		if entry.Mode().IsDir() {
			continue
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		err = put(root, dest, src, int64(entry.UncompressedSize64), overwrite)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// This subprocess is deliberately started after dropping all root groups and IDs.
func FileWorker(args []string) error {
	if len(args) != 4 || os.Geteuid() == 0 || !safePath(args[1]) {
		return errors.New("invalid site file request")
	}
	syscall.Umask(0027)
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer root.Close()
	name := args[1]
	overwrite := args[2] == "true"
	if name == "." && args[0] != "list" {
		return errors.New("select a file or subdirectory")
	}
	switch args[0] {
	case "list":
		d, err := root.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer d.Close()
		items := []item{}
		entries, err := d.ReadDir(2001)
		if err != nil && err != io.EOF {
			return err
		}
		for _, entry := range entries {
			if !safePath(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			info, e := entry.Info()
			if e != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
				continue
			}
			items = append(items, item{entry.Name(), info.IsDir(), info.Size()})
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"items": items, "limited": len(entries) > 2000})
	case "read", "download":
		f, e := regular(root, name)
		if e != nil {
			return e
		}
		defer f.Close()
		if args[0] == "read" {
			data, e := io.ReadAll(io.LimitReader(f, (256<<10)+1))
			if e != nil {
				return e
			}
			if len(data) > 256<<10 || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
				return errors.New("the editor accepts UTF-8 text up to 256 KiB")
			}
			return json.NewEncoder(os.Stdout).Encode(map[string]string{"text": string(data)})
		}
		_, e = io.Copy(os.Stdout, f)
		return e
	case "upload":
		size, err := strconv.ParseInt(args[3], 10, 64)
		if err != nil || size < 0 || size > 64<<20 {
			return errors.New("invalid upload size")
		}
		return put(root, name, os.Stdin, size, overwrite)
	case "mkdir":
		return root.Mkdir(name, 0750)
	case "extract":
		return unpack(root, name, overwrite)
	case "remove":
		return root.Remove(name)
	}
	return errors.New("unknown file action")
}
func fileMethod(action string) string {
	switch action {
	case "read", "list", "download":
		return http.MethodGet
	case "upload", "extract", "remove", "mkdir":
		return http.MethodPost
	}
	return ""
}

func (m *Manager) files(w http.ResponseWriter, r *http.Request, s Site) error {
	q := r.URL.Query()
	name := q.Get("path")
	if name == "" {
		name = "."
	}
	action := q.Get("action")
	method := fileMethod(action)
	if method == "" || r.Method != method || !safePath(name) {
		return errors.New("invalid path or method")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	c, err := s.process(ctx, exe, "--site-file", action, name, strconv.FormatBool(q.Get("replace") == "yes"), strconv.FormatInt(r.ContentLength, 10))
	if err != nil {
		return err
	}
	if action == "upload" {
		if r.ContentLength < 0 || r.ContentLength > 64<<20 {
			return errors.New("choose a file up to 64 MiB")
		}
		c.Stdin = http.MaxBytesReader(w, r.Body, 64<<20)
	}
	if action == "download" {
		attachment(w, path.Base(name))
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	var msg brief
	c.Stderr = &msg
	c.Stdout = w
	if err = c.Run(); err != nil {
		if len(msg.value) > 0 {
			return errors.New(strings.TrimSpace(string(msg.value)))
		}
		return errors.New("site file operation failed")
	}
	if method == http.MethodPost {
		_, err = io.WriteString(w, `{"ok":true}`)
	}
	return err
}
