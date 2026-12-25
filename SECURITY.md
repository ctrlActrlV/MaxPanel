# Security and operations

MaxPanel is a single-administrator host control panel. The installed service runs as root to operate systemd, deploy sites, install packages, manage databases and control UFW. Treat its session cookie, release channel and state backups as privileged material. Use a dedicated management address, private network or SSH tunnel, and keep a separate way to reach the server.

## Supported scope

Use the latest reviewed stable release for a single administrator and trusted sites. Earlier versions receive fixes through upgrades. This project needs a separate review before hosting untrusted customers. The panel has no independent tenant security boundary. Keep a working SSH session and a private backup when upgrading.

## Trust and access

- The generated certificate is self-signed. Verify its SHA-256 fingerprint over an existing trusted connection. Keep system time synchronized for authenticator codes. After enrollment or login, wait for a fresh code before another protected action. The last accepted time step persists across restarts. Restoring an older backup also rolls back that record.
- An unused setup token survives a restart. The first successful account creation consumes it. The web API never returns the token. Run `sudo maxpanel-ctl setup-token` locally to read it.
- New passwords use Go's PBKDF2-HMAC-SHA256 with a random salt and 600,000 iterations. Existing v0.1 hashes remain readable. Change the password after upgrading to adopt the new work factor.
- Sessions last up to 12 hours in memory. A restart, password change or two-factor change invalidates all sessions. HTTPS uses a host-only, Secure, HttpOnly, SameSite=Strict cookie. Cookies span ports on a hostname. Reserve the management hostname and keep it separate from every website and alias. Restrict TCP 8443 at the provider firewall or bind to loopback. Rate limits use the direct connection address. A reverse proxy can cause clients to share limits.
- The local state includes the password hash, the authenticator key and up to 200 audit records. The UI shows the latest 50. These records are for troubleshooting. Root can modify them. Protect backups separately. Keep the state directory and state.json private to the service user (0700 and 0600).
- Responses with account data or logs should stay private. Do not share journals or screenshots that include access tokens or sensitive host information.
- Restrict repository write access. A checksum downloaded with its payload detects a transfer error. Trust in the release still depends on the publisher and distribution channel.
- Firewall safeguards cover common port rules. Confirm the configured SSH port, provider firewall and recovery console before changing access. External administrators can change rule numbers at any time.

## Reporting a problem

Use private vulnerability reporting in the repository's Security tab when enabled. Otherwise request a private contact from the maintainer without publishing sensitive details. Include the affected version, architecture, expected behavior and a minimal synthetic test case. Omit keys, passwords, real account state and customer data.

## Hosting boundaries

Use this release for your own trusted websites and application code. Do not sell shared hosting to untrusted tenants using this release. Unix accounts, PHP pools and service restrictions reduce accidental cross-site access. They share the kernel, network and database server. A compromised application can still reach local network services. Only expose intended HTTP backends through the proxy. Keep database access local. Set up a separate VM for each trust boundary. Keep the control panel on a dedicated management hostname and do not proxy the administrative port to public websites.

- Publishing a site's files or installing its dependencies can run code as the site account. Manage only projects and dependency sources you trust. Nginx configuration is generated from structured values. The file manager runs as the site user and restricts operations to its content directory. Keep private keys, environment files, archives and database dumps outside public roots even when Nginx denies common sensitive names.
- Use backups before runtime, DNS, certificate and application changes. The catalog and database credentials in `/var/lib/maxpanel/hosting` are private. Backup archives can include passwords and customer data. Never put them under a public document root.
- Review package sources before allowing installation. WordPress uses an HTTPS download from wordpress.org. Optional Node.js distributions use the HTTPS release manifest on nodejs.org. A downloaded checksum relies on that same publisher. Keep installed software updated.
- Only import trusted SQL. Database imports use the site's restricted user. The server keeps a backup before an import. Avoid simultaneous external writes during changes. Check disk space, application state and database credentials afterward.
- A successful ACME request needs public DNS and port 80 for every domain. Keep HTTPS enabled before entering website credentials. Check certificate renewal, disk space, software updates and backups routinely.
