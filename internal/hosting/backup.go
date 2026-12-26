package hosting

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func (m *Manager) archive(s Site, id string) string { return m.dir + "/backups/" + s.ID + "/" + id }
func (m *Manager) backups(s Site) []string {
	result := []string{}
	list, _ := os.ReadDir(m.archive(s, ""))
	for _, entry := range list {
		if entry.IsDir() && backupID.MatchString(entry.Name()) {
			result = append(result, entry.Name())
		}
	}
	slices.Reverse(result)
	return result
}
func (m *Manager) backup(s Site) (string, error) {
	m.step("Backing up website files")
	id := time.Now().UTC().Format("20060102-150405") + "-" + random(3)
	dir := m.archive(s, ".partial-"+id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	raw, _ := json.MarshalIndent(s, "", "  ")
	if err := atomicWrite(dir+"/site.json", raw, 0600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	c, err := s.process(ctx, "/usr/bin/tar", "--one-file-system", "-czf", "-", ".")
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(dir+"/files.tar.gz", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	c.Stdout = f
	err = c.Run()
	if err == nil {
		err = f.Sync()
	}
	f.Close()
	if err != nil {
		return "", errors.New("file backup failed. Check disk space and try again when files are stable")
	}
	if s.Database {
		m.step("Exporting the website database")
		f, err = os.OpenFile(dir+"/database.sql.gz", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "", err
		}
		zw := gzip.NewWriter(f)
		err = m.databaseStream(s, nil, zw)
		if e := zw.Close(); err == nil {
			err = e
		}
		if err == nil {
			err = f.Sync()
		}
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return id, os.Rename(dir, m.archive(s, id))
}
func (m *Manager) download(s Site, id string, w io.Writer) error {
	if !backupID.MatchString(id) {
		return errors.New("invalid backup")
	}
	dir := m.archive(s, id)
	if !exists(dir + "/site.json") {
		return errors.New("backup unavailable")
	}
	tw := tar.NewWriter(w)
	for _, name := range []string{"site.json", "files.tar.gz", "database.sql.gz"} {
		f, err := os.Open(filepath.Join(dir, name))
		if os.IsNotExist(err) && name == "database.sql.gz" {
			continue
		}
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Name: name, Size: info.Size(), Mode: 0600, ModTime: info.ModTime()})
		}
		if err == nil {
			_, err = io.Copy(tw, f)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	return tw.Close()
}
func (m *Manager) restoreDB(s Site, id string) error {
	f, err := os.Open(m.archive(s, id) + "/database.sql.gz")
	if err != nil {
		return err
	}
	defer f.Close()
	reader, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer reader.Close()
	return m.databaseStream(s, reader, nil)
}
func (m *Manager) restore(s Site, id string) (err error) {
	if !backupID.MatchString(id) {
		return errors.New("invalid backup")
	}
	dir := m.archive(s, id)
	if !exists(dir + "/files.tar.gz") {
		return errors.New("missing backup")
	}
	if exists(dir+"/database.sql.gz") != s.Database {
		return errors.New("database configuration differs from the selected backup. Download it to recover manually")
	}
	previous, err := m.backup(s)
	if err != nil {
		return err
	}
	m.step("Restoring files and database")
	staging := s.Home() + "/.restore-" + random(6)
	if err = contentDir(s, staging, !s.App()); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	file, err := os.Open(dir + "/files.tar.gz")
	if err != nil {
		return err
	}
	defer file.Close()
	if err = asSite(s, file, "/usr/bin/tar", "-xzf", "-", "--no-same-owner", "--same-permissions", "-C", staging); err != nil {
		return err
	}
	if s.Kind == "wordpress" {
		if err = repairPublic(s, staging); err != nil {
			return err
		}
	}
	restart := s.App() && !s.Paused
	if !s.Paused {
		paused := s
		paused.Paused = true
		if err = publish(paused); err != nil {
			return err
		}
		defer func() { err = errors.Join(err, publish(s)) }()
		if restart {
			if err = stopApp(s); err != nil {
				return err
			}
			defer func() {
				// Restart the original app if the swap or activation failed.
				if restart {
					err = errors.Join(err, setupRuntime(s))
				}
			}()
		}
	}
	// Keep the working tree until the restored runtime has actually started.
	old := s.Home() + "/.previous-" + random(6)
	return swapContent(s.Root(), staging, old, func() error {
		if s.Database {
			if err := m.restoreDB(s, id); err != nil {
				return err
			}
		}
		if s.PHP() {
			return reloadPHP(s.Runtime)
		}
		if restart {
			if err := setupRuntime(s); err != nil {
				return errors.Join(err, stopApp(s))
			}
			restart = false
		}
		return nil
	}, func() error {
		var rollback error
		if s.Database {
			rollback = m.restoreDB(s, previous)
		}
		if s.PHP() {
			rollback = errors.Join(rollback, reloadPHP(s.Runtime))
		}
		return rollback
	})
}

func swapContent(root, staging, old string, activate, recoverState func() error) error {
	if err := os.Rename(root, old); err != nil {
		return err
	}
	if err := os.Rename(staging, root); err != nil {
		return errors.Join(err, os.Rename(old, root))
	}
	if err := activate(); err != nil {
		return errors.Join(err, os.Rename(root, staging), os.Rename(old, root), recoverState())
	}
	return os.RemoveAll(old)
}
