# Installing MaxPanel

Use the command for the release you want. Each command pins the checksum of that version’s online installer.

Use an IPv4 Debian, Ubuntu or Raspberry Pi OS server booted with systemd.
Choose a trusted release and check its SHA-256 against the release manifest before running it as root.
Keep your SSH connection and provider console available until sign-in works.

## Install from GitHub in one command

Open the [MaxPanel v0.5.1 release notes](https://github.com/ctrlActrlV/MaxPanel/releases/tag/v0.5.1). Restrict TCP 8443 at the provider firewall first. Copy the single shell command from that version's notes into the server terminal. It needs curl, ca-certificates, sha256sum and sudo. If you are already root, replace `sudo bash` with `bash`. To listen only on loopback, replace `sudo bash` with `sudo MAXPANEL_BIND=127.0.0.1 bash`.

The command downloads the tagged installer over HTTPS into a temporary file. A failed download or checksum mismatch stops installation before sudo. The installer checks the binary for the detected architecture before activation. The command and its digest come from the same publisher. Verify the publisher, repository and release. For an independent check against the GitHub workflow identity, see the public source repository's RELEASING.md.

## Install from a local file

Obtain `maxpanel-v0.5.1.run` and `SHA256SUMS.txt` from the same release. Verify the installer against its checksum, then copy it to your server.

```sh
sudo bash maxpanel-v0.5.1.run
```

If you have the ZIP instead, extract it and run `sudo bash ./install.sh` in the extracted folder.
The offline installer selects a bundled AMD64, ARM64, ARMv7 or ARMv6 binary. It uses Bash, standard system utilities, flock, systemctl and, for the .run package, tar and gzip. A standalone package defers Nginx to the first site unless MAXPANEL_NGINX=1 is set. A fresh GitHub network install includes Nginx by default. MAXPANEL_NGINX=0 defers it. Website provisioning needs working APT sources and network access for missing components.
If signed in as root, omit sudo.

The default is HTTPS on all IPv4 interfaces, TCP 8443. Restrict inbound access to your administrative network.
MaxPanel leaves local and provider firewall rules alone. On a server with custom SSH settings, specify the actual port explicitly.
For a tunnel-only installation with SSH on port 2222, run these commands, first on the server and then on your workstation.

```sh
sudo MAXPANEL_BIND=127.0.0.1 MAXPANEL_PORT=9443 MAXPANEL_SSH_PORT=2222 bash maxpanel-v0.5.1.run
ssh -N -L 9443:127.0.0.1:9443 -p 2222 user@server
```

Visit `https://127.0.0.1:9443` for that tunnel or use the URL printed by the default install.
Behind NAT, substitute your reachable server IP. Compare the self-signed certificate's SHA-256 fingerprint with `sudo maxpanel-ctl info` over SSH before accepting it.
Retrieve the one-time token over SSH with `sudo maxpanel-ctl setup-token`. Create an administrator, then set up an authenticator in Security.
Treat panel access like administrative access to the host.

## If the panel stops opening

Keep an existing SSH session open. In v0.5.1, run `sudo maxpanel-ctl doctor` over SSH or from the provider console. It checks the service and verifies local HTTPS against the panel certificate and version. A local success does not establish access from your computer. The check makes no firewall changes.

For v0.5.0, run `sudo maxpanel-ctl info` and `sudo maxpanel-ctl status`. Note the HTTPS address, panel port and SSH port.

- If the service is down, read `sudo maxpanel-ctl logs` and check the configuration before restarting it.
- If HTTPS works locally, compare your current public IP with the allowed sources in both the provider firewall and `sudo ufw status numbered`. A new network or VPN can change your address. Keep management ports restricted.
- If SSH still works, use the tunnel command from `doctor`. Substitute your SSH account and host for `user@server`. For a manual tunnel, send traffic to `127.0.0.1` for an all-interfaces listener (`0.0.0.0`). For a listener bound to a specific IP, use that exact address as the destination.

For example, if the panel listens on `192.0.2.10:8443` and SSH uses port 22, run this on your computer after replacing the example address and SSH destination.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:9443:192.0.2.10:8443 -p 22 user@server
```

Keep the terminal open. Visit `https://127.0.0.1:9443` and compare the fingerprint with `sudo maxpanel-ctl info` over SSH. If the fingerprints differ, stop. Close the tunnel with Ctrl+C. If both SSH and HTTPS are blocked, use the provider’s independent console to review the rules. Verify a new connection before removing any previously working rule.

## First website

Select **Websites**, then **Add website**. Choose the site type and enter one complete domain. Additional addresses are optional. See [the hosting guide](HOSTING.md) for deployment, software choices, certificates and site backups.

## Upgrading to v0.5.1

Back up the panel and each website before upgrading. Keep SSH open. Wait for uploads and hosting jobs to finish. Run the pinned v0.5.1 command from the [release notes](https://github.com/ctrlActrlV/MaxPanel/releases/tag/v0.5.1) or use the verified v0.5.1 offline installer. No database migration is required.

Run `sudo maxpanel-ctl doctor` over SSH to check local HTTPS. Reload the panel and sign in with your existing account. Open **Websites** to find all sites and server components. Check a live page on each site and confirm the version shown in the panel.

## Upgrading to v0.3.3

Save a panel backup and download private website backups first. Wait for website jobs and uploads to finish before reinstalling. The installer and maintenance commands share a lock with the service starting in v0.3.1. Keep the original installer and a separate SSH session available for recovery. Sign in again after the service restarts.

Check that /var/lib/maxpanel and its state.json belong to root, with permissions 0700 and 0600 respectively. Check for symlinks and invalid restored site records before upgrading. A panel with unsafe state or a malformed catalog will refuse to start. Restore from a trusted backup if ownership or contents are unexpected. For GitHub upgrades, confirm the stored MP_REPO matches your publisher. Changing publisher requires deliberate review of /etc/maxpanel/maxpanel.conf.

Version 0.3.3 changes how a failed website restore is handled. It uses the existing backup format and requires no database migration. Check the site response and application logs after a restore. If a previous restore failed on an older version, verify the active files and database before making another change.

### Upgrading from versions before v0.3.2

Existing sites retain their installed Nginx files. In a maintenance window, pause and resume each active site in Websites to regenerate its rules. A paused site receives the new rules on resume. Check custom changes and keep a configuration backup first. Verify each hostname, HTTPS redirect and application afterward.

Review the runtime shown on each PHP or WordPress website. Versions before v0.3.1 could choose a different installed PHP release during creation. Use **Apply runtime** to change it. If WordPress uploads from the previous release do not display, use **Site → Repair file access**. See the hosting guide for scope and recovery.

## Maintenance

- Use [the access checks](#if-the-panel-stops-opening) to diagnose startup or connection problems.
- Run `sudo maxpanel-ctl backup` in a private directory. Keep this file encrypted off the server. It contains the password hash, authenticator secret, audit data, configuration, TLS key and hosting catalog with database credentials. Back up each website separately. The panel backup does not contain application files, website databases or the operating system accounts needed to serve them.
- To update, run a newer offline installer. For a pinned update, use the new release’s one-line command. GitHub installations also support `sudo maxpanel-ctl update` to retrieve the latest installer and verify its digest against the same repository’s release manifest. Back up first. The installer reuses the stored address and ports. It attempts to restore prior files and service state if activation or the HTTPS check fails.
- For recovery, use `sudo maxpanel-ctl reset-password` or `sudo maxpanel-ctl reset-totp`. Both interrupt active sessions. Resetting the password keeps the authenticator enabled.
- To restore a trusted backup on an installed server, stop MaxPanel, inspect the tar contents, extract it as root to /, and run the matching release installer. Verify sign-in and the certificate again. Restoring older state also restores older credentials.
- The generated certificate lasts two years. Before expiry, back up, stop MaxPanel, move /etc/maxpanel/tls to a private location and rerun the installer. Verify the new fingerprint. Health checks expect the generated certificate to cover 127.0.0.1.
- `sudo maxpanel-ctl uninstall` keeps settings and data. To remove them too, use `sudo MAXPANEL_PURGE_DATA=1 maxpanel-ctl uninstall`. Purging is blocked while sites are registered. It permanently removes /etc/maxpanel and /var/lib/maxpanel, including all remaining site archives. Normal removal leaves websites and runtime packages installed. Review any firewall rules you set separately.
