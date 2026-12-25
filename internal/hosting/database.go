package hosting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var keyFormat = regexp.MustCompile(`^[0-9a-f]{48}$`)

func (m *Manager) readKey(s Site) ([]byte, error) {
	value, err := os.ReadFile(m.key(s.ID))
	if err != nil || !keyFormat.Match(value) {
		return nil, errors.New("missing or invalid database credentials. Check the panel backup")
	}
	return value, nil
}

func sql(query string) error {
	return run(strings.NewReader(query), databaseClient(), "--no-defaults", "--protocol=socket", "-uroot", "--batch", "--skip-column-names")
}
func (m *Manager) makeDB(s Site) error {
	if err := m.ensure("database"); err != nil {
		return err
	}
	secret := random(24)
	if exists(m.key(s.ID)) {
		return errors.New("database credentials already exist")
	}
	if err := atomicWrite(m.key(s.ID), []byte(secret), 0600); err != nil {
		return err
	}
	if err := sql("CREATE DATABASE " + s.ID + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;"); err != nil {
		os.Remove(m.key(s.ID))
		return errors.New("cannot create database. Verify administrator access over the local database socket")
	}
	account := "'" + s.ID + "'@'localhost'"
	err := sql("CREATE USER " + account + " IDENTIFIED BY '" + secret + "';")
	if err == nil {
		err = sql("GRANT ALL PRIVILEGES ON " + s.ID + ".* TO " + account + ";")
		// Verify the Unix account can reach the socket as well as the server administrator.
		if err == nil {
			if e := m.databaseStream(s, strings.NewReader("SELECT 1;"), io.Discard); e != nil {
				err = errors.New("the website user cannot access the local database. Check socket permissions and user authentication")
			}
		}
		if err != nil {
			_ = sql("DROP USER " + account + ";")
		}
	}
	if err != nil {
		_ = sql("DROP DATABASE " + s.ID + ";")
		os.Remove(m.key(s.ID))
	}
	return err
}
func (m *Manager) dropDB(s Site) error {
	if err := sql("DROP USER IF EXISTS '" + s.ID + "'@'localhost'; DROP DATABASE IF EXISTS " + s.ID + ";"); err != nil {
		return err
	}
	return os.Remove(m.key(s.ID))
}
func (m *Manager) rotate(s Site) error {
	if !s.Database || s.Kind == "wordpress" {
		return errors.New("automatic password changes are unavailable for this site")
	}
	prev, err := m.readKey(s)
	if err != nil {
		return err
	}
	change := func(value string) error {
		return sql("ALTER USER '" + s.ID + "'@'localhost' IDENTIFIED BY '" + value + "';")
	}
	secret := random(24)
	if err = change(secret); err != nil {
		return err
	}
	if err = atomicWrite(m.key(s.ID), []byte(secret), 0600); err != nil {
		return errors.Join(err, change(string(prev)))
	}
	return nil
}
func (m *Manager) databaseStream(s Site, in io.Reader, out io.Writer) error {
	secret, err := m.readKey(s)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	name := databaseClient()
	args := []string{"--no-defaults", "--protocol=socket", "--user=" + s.ID}
	if in == nil {
		if available("mariadb-dump") {
			name = "mariadb-dump"
		} else {
			name = "mysqldump"
		}
		args = append(args, "--single-transaction", "--quick", "--skip-lock-tables", "--no-tablespaces")
	} else {
		args = append(args, "--binary-mode", "--local-infile=0")
	}
	c, err := s.process(ctx, name, append(args, s.ID)...)
	if err != nil {
		return err
	}
	c.Dir = "/"
	c.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LANG=C.UTF-8"}
	c.Env = append(c.Env, "MYSQL_PWD="+string(secret))
	c.Stdin = in
	c.Stdout = out
	if err = c.Run(); err != nil {
		return errors.New("database transfer failed. Check the local database and disk capacity")
	}
	return nil
}
func (m *Manager) wordpress(s Site, r Request) error {
	m.step("Downloading WordPress from wordpress.org")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	download := exec.CommandContext(ctx, "curl", "-q", "-fsSL", "--proto", "=https", "--max-time", "180", "--max-filesize", "134217728", "https://wordpress.org/latest.tar.gz")
	pipe, err := download.StdoutPipe()
	if err != nil {
		return err
	}
	if err = download.Start(); err != nil {
		return err
	}
	extract := asSite(s, pipe, "/usr/bin/tar", "-xzf", "-", "--strip-components=1", "--no-same-owner", "--no-same-permissions")
	pipe.Close()
	if err = download.Wait(); err != nil || extract != nil {
		return errors.New("could not download and extract WordPress. Verify access to wordpress.org")
	}
	if err = asSite(s, nil, "/usr/bin/chmod", "-R", "u=rwX,g=rX,o=", "."); err != nil {
		return err
	}
	if err = repairPublic(s, s.Root()); err != nil {
		return err
	}
	pw, err := m.readKey(s)
	if err != nil {
		return err
	}
	config := fmt.Sprintf(`<?php
define('DB_NAME','%s');
define('DB_USER','%s');
define('DB_PASSWORD','%s');
define('DB_HOST','localhost');
define('DB_CHARSET','utf8mb4');
define('DB_COLLATE','');
define('DISALLOW_FILE_EDIT',true);
$scheme = (!empty($_SERVER['HTTPS']) && $_SERVER['HTTPS'] !== 'off') ? 'https://' : 'http://';
define('WP_HOME', $scheme . '%s');
define('WP_SITEURL', WP_HOME);
$table_prefix = 'wp_';
`, s.ID, s.ID, pw, s.Domain)
	for _, key := range []string{"AUTH_KEY", "SECURE_AUTH_KEY", "LOGGED_IN_KEY", "NONCE_KEY", "AUTH_SALT", "SECURE_AUTH_SALT", "LOGGED_IN_SALT", "NONCE_SALT"} {
		config += "define('" + key + "','" + random(48) + "');\n"
	}
	config += "require_once __DIR__ . '/wp-settings.php';\n"
	if err = asSite(s, strings.NewReader(config), "/usr/bin/tee", "wp-config.php"); err != nil {
		return err
	}
	if err = asSite(s, nil, "/usr/bin/chmod", "600", "wp-config.php"); err != nil {
		return err
	}
	if r.Title == "" {
		r.Title = s.Domain
	}
	m.step("Creating the WordPress administrator")
	input, _ := json.Marshal([]string{s.Domain, r.Title, r.Admin, r.Email, r.Password})
	const installer = `
 [$domain,$title,$admin,$email,$password]=json_decode(stream_get_contents(STDIN),true);
 $_SERVER['HTTP_HOST']=$domain;
 $_SERVER['SERVER_NAME']=$domain;
 $_SERVER['REQUEST_URI']='/';
 $_SERVER['SERVER_PORT']=80;
 $_SERVER['SERVER_PROTOCOL']='HTTP/1.1';
 define('WP_INSTALLING',true);
 define('DISABLE_WP_CRON',true);
 function wp_mail(...$args){return true;}
 require 'wp-load.php';
 require_once ABSPATH.'wp-admin/includes/upgrade.php';
 $result=wp_install($title,$admin,$email,true,'',$password);
 if (!is_array($result) || empty($result['user_id']) || !is_blog_installed()) exit(1);
 echo 'installed';
 `
	c, err := s.process(ctx, "/usr/bin/php"+s.Runtime, "-d", "memory_limit=128M", "-r", installer)
	if err != nil {
		return err
	}
	c.Stdin = strings.NewReader(string(input))
	var b brief
	c.Stdout = &b
	if err = c.Run(); err != nil || !strings.HasSuffix(string(b.value), "installed") {
		return errors.New("WordPress initialization failed. Check PHP extensions and database access")
	}
	return nil
}
