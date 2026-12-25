package hosting

import (
	"errors"
	"io"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// A site account cannot retain the setgid bit when tar or chmod updates a
// directory owned by the Nginx group. Restore inheritance on public content
// without granting the site user membership in other sites' web groups.
func repairPublic(s Site, path string) error {
	if s.App() || s.Kind == "proxy" {
		return errors.New("no public web root")
	}
	cred, err := s.identity()
	if err != nil {
		return err
	}
	group, err := user.LookupGroup("www-data")
	if err != nil {
		return err
	}
	web, err := strconv.Atoi(group.Gid)
	if err != nil || web <= 0 {
		return errors.New("invalid web group")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	root := os.NewFile(uintptr(fd), path)
	defer root.Close()
	return repairEntry(root, cred.Uid, cred.Gid, web, 0)
}

// Work on open descriptors. Ignore links, special files, unrelated owners
// and private content. Keep the original permission bits on regular files.
func repairEntry(f *os.File, uid, gid uint32, web, depth int) error {
	if depth > 64 {
		return errors.New("too many nested website folders")
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st := info.Sys().(*syscall.Stat_t)
	if st.Uid != uid || (st.Gid != gid && int(st.Gid) != web) {
		return nil
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() || st.Nlink != 1 || info.Mode().Perm()&0040 == 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
			return nil
		}
		if int(st.Gid) != web {
			return f.Chown(-1, web)
		}
		return nil
	}
	if info.Mode().Perm()&0010 == 0 {
		return nil
	}
	if int(st.Gid) != web {
		if err = f.Chown(-1, web); err != nil {
			return err
		}
	}
	if int(st.Gid) != web || info.Mode()&os.ModeSetgid == 0 {
		if err = f.Chmod(info.Mode() | os.ModeSetgid); err != nil {
			return err
		}
	}
	for {
		entries, err := f.ReadDir(96)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() && !entry.Type().IsRegular() {
				continue
			}
			name := entry.Name()
			// Only fix a regular file that needs a group change. Most files
			// inherit the correct group when extracted.
			childInfo, e := entry.Info()
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				return e
			}
			if !childInfo.IsDir() && (!childInfo.Mode().IsRegular() || int(childInfo.Sys().(*syscall.Stat_t).Gid) == web) {
				continue
			}
			flags := syscall.O_RDONLY | syscall.O_CLOEXEC | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
			if childInfo.IsDir() {
				flags |= syscall.O_DIRECTORY
			}
			fd, e := syscall.Openat(int(f.Fd()), name, flags, 0)
			if e == syscall.ENOENT || e == syscall.ELOOP {
				continue
			}
			if e != nil {
				return e
			}
			child := os.NewFile(uintptr(fd), f.Name()+"/"+name)
			e = repairEntry(child, uid, gid, web, depth+1)
			child.Close()
			if e != nil {
				return e
			}
		}
	}
}
