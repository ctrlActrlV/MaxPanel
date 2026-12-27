# Website hosting

## Before you start

Use a Debian-family host booted with systemd. The one-command installer serves the control panel on TCP 8443. For public sites, route ports 80 and 443 to Nginx. Leave the panel restricted to a management network or SSH tunnel. Use a different hostname for the panel than for your websites. Keep the root account, APT configuration and release channel under your control.

The panel uses the local package manager. Creating a site can install packages and start services. The default layout expects distribution Nginx with /etc/nginx/conf.d included, a www-data worker account and distribution PHP-FPM configuration. Start on a clean host. Back up existing configurations before adopting an active server. MaxPanel does not import existing virtual hosts or modify provider DNS.

## Publish a website

Start from **Overview** or **Websites**. Search by domain or alias with **Ctrl K** or **Command K**. **Databases** and **Backups** open the corresponding controls for a selected website. The connection column shows the configured protocol. Open **Manage → Domains** to review HTTPS.

1. Open **Websites → Add website**. Choose the type and enter the primary domain. A subdomain such as `shop.example.com` is enough. Use **Add another domain** only when another full name should open the same site. Up to 15 extra domains are supported. Paste a comma-separated list to fill several rows. A nickname like `shop` is incomplete. No www address is added automatically. Use ASCII or punycode. Pasting `https://SHOP.example.com/` fills in `shop.example.com`. HTTPS is a separate choice.
2. At your DNS provider, point the A record for each name to the server's public IPv4 address. Remove stale AAAA records if the server does not serve IPv6. You can set up a website before DNS propagates.
3. Choose the runtime and database settings, then select **Create website**. Keep the server online while the background task finishes. Reopen Websites to check an active job after navigation. Check for an existing site before retrying. One change runs at a time.
4. Open **Manage → Files** to publish content. Upload individual files up to 64 MiB, or upload a ZIP of the project contents and select **Extract**. Put the entry file at the archive root. Extraction replaces matching files and can leave partial changes on error. Back up first. Archives are limited to 32 MiB compressed, 192 MiB expanded, 10,000 entries and 64 MiB per file. Use SSH for larger deployments. Remove archives after deployment.
5. Request HTTPS during creation if DNS is ready, or use **Domains → Enable HTTPS** afterward. Certbot validates the primary name and every alias via HTTP on port 80. Nginx serves the challenge from a central folder, redirects other HTTP requests to HTTPS and reloads after certificate renewal. Check the certbot timer if renewal fails. If initial issuance fails, fix DNS or reachability and retry on the existing HTTP site. Avoid entering credentials on public HTTP.

Each website tab has its own address. Bookmark a folder, file, database import or backup recovery page. Unsaved file changes prompt before leaving. If some uploads fail, check the per-file results and retry only the affected files. Choose **Replace matching files** only when intended. Reverse proxies serve an existing HTTP application and have no file manager.

## Check a website certificate

In v0.5.1, open **Websites → Manage → Domains** on a site with HTTPS enabled. The page reads the local certificate, checks coverage for all saved names and shows the expiry in your browser’s local time. It also reports the Certbot renewal timer. Opening the page does not request a certificate. Reload the page to check again.

An active timer alone does not confirm a successful renewal. Check the certificate presented to an outside browser and compare the expiry. If the timer is inactive or a recent renewal failed, review `sudo systemctl status certbot.timer` and `sudo journalctl -u certbot.service -n 50`. Verify DNS and public HTTP access for every name. **Run Certbot** (called **Check certificate** in v0.5.0) can contact the certificate authority. Use it after correcting the problem. The panel’s own management certificate is separate.

## Site types

| Type | What runs | Deploy your content |
| --- | --- | --- |
| Static HTML | Nginx | Replace index.html and upload assets. No language runtime. |
| PHP | A dedicated PHP-FPM pool with idle workers released | Replace index.php. Select an installed 8.x version or request an 8.x package available through the configured APT repositories. |
| WordPress | PHP, a dedicated database and a downloaded WordPress installation | Provide a title, contact email and new administrator credentials. Open WordPress admin once HTTPS works. |
| Node.js | A systemd service as the website user | Use a relative .js, .cjs or .mjs entry or npm start. Bind to 127.0.0.1 on process.env.PORT. |
| Python | One Gunicorn worker per app with a Python virtual environment | Upload a WSGI project. Set the module and callable, for example app:application. |
| Reverse proxy | Nginx forwarding to an existing HTTP server | Supply a loopback port from 1024 to 65535. Only forward a service intended for public access. |

**Node.js and Python** create a working starter. Upload the project and use **Install dependencies** with package.json or requirements.txt. This runs npm install --omit=dev or pip install as the site account. Install only trusted projects. Native extensions may need additional build tools. Select the entry point and apply the runtime. If the app cannot start, review **Logs → Application log**. For ASGI, a custom process manager or another language, run the process separately and use Reverse proxy.

Node.js can use the system package or the official Node 22 and 24 Linux distributions on AMD64 and ARM64. ARMv7 offers Node 22 where published. MaxPanel checks the archive against the SHA-256 manifest retrieved over HTTPS from nodejs.org and installs it under /opt/maxpanel/node. Installed major versions are reused. Keep optional runtimes patched. Older boards depend on available OS packages. Additional PHP releases depend on your configured APT sources. MaxPanel does not add third-party repositories.

**WordPress** downloads the current core archive from wordpress.org and initializes the database locally before publishing. WordPress mail, themes, extensions, updates and off-site backups remain the operator's responsibility. WordPress configuration follows the request protocol. Its database password is managed separately from panel and WordPress passwords.

## Files, accounts and databases

Only upload files intended for the chosen site. Keep credentials, private keys and backups outside public directories. New Nginx configurations reject unknown hosts and block common key, database and backup extensions in public roots. The file manager preserves private read permissions on replacement and rejects duplicate ZIP paths. Inspect archives before deploying. The exclusions are a precaution and cannot classify every secret.

Each site gets a generated Linux account with no login shell and a folder under /srv/maxpanel. The web root is public for static sites, PHP and WordPress. App code lives in app. PHP runs as the site account and Nginx uses a dedicated FastCGI socket. File operations run under that account. The text editor supports UTF-8 files up to 256 KiB. Only empty directories can be deleted from the browser. Keep secrets out of public content. Templates block common sensitive filenames, but cannot recognize every private file.

MaxPanel creates one local database and user per site on request. It uses the administrator's local MariaDB or MySQL socket and the distribution client. It installs MariaDB when no compatible server is present. Existing installations must permit local socket administration. Use **Database** to show credentials, download SQL, import a trusted SQL file up to 64 MiB, or reset a password. Update your app configuration immediately after a reset. The WordPress password is not independently rotatable here. SQL imports run under the site's database account and can replace existing tables. They do not migrate arbitrary grants, users or routines from other servers.

### WordPress file access

New installations and restores set group inheritance on the public WordPress folders. If files added under v0.3.0 return permission errors, open **Site → Repair file access**. MaxPanel creates a backup and restores the Nginx group on applicable site-owned folders and group-readable files. This can make those files publicly readable through Nginx. Review the web root for sensitive files before confirming. The repair skips links, unrelated owners and private files such as the default wp-config.php. It cannot override a custom Nginx rule, fix DNS or replace missing files.

The database setup checks that the website user can connect before returning credentials. If this fails, check that the distribution database service is running, the local Unix socket is reachable by the site account and the database administrator can connect locally. Keep credentials private.

## Backups, recovery and removal

Create a website backup before deploying changes. Backups are stored in /var/lib/maxpanel/hosting/backups under the site ID. Download the TAR and keep it encrypted off the server. It contains site.json, files.tar.gz and, when applicable, database.sql.gz. It excludes the Python virtual environment, system packages, external services and the panel's own state. Reinstall app dependencies after restoring if needed. Pause a busy site and stop external writers for a consistent snapshot.

**Restore** restores the content and imports the saved database tables for that site. It creates a recovery backup first. It does not revert runtime settings, aliases, passwords, certificates or tables absent from the dump. Verify application credentials after a database password change. A failed SQL import can require manual cleanup of objects the import added. The panel backup command saves site metadata and database credentials separately from website backups.

Since v0.3.3, an active Node.js or Python app must start listening before the restore discards the previous files. If startup, PHP reload or database import fails, MaxPanel attempts to recover the previous files and reimport the tables from the automatic backup. A paused app stays stopped until you resume it. Verify the site and database after any failure, especially if the log also reports a recovery error. Keep an independent copy of important data.

**Delete website** requires the exact domain and creates a final local backup. It removes the managed configuration, account, files and attached database. Keep the site ID to find the remaining archive on disk. For migration or a deleted site, create a replacement, restore files to its web root under its new account, import SQL into the new database and update credentials. Monitor disk usage and remove expired backups. Panel removal keeps served websites. Purging the panel removes retained backups and is refused while a site remains registered.

## Running on 512 MiB

Begin with static sites or a lightweight proxy. Nginx is shared. PHP uses on-demand workers, with up to two per pool. Node and Python each have an independent 160 MiB systemd ceiling. MaxPanel has a 64 MiB service ceiling. Limits are ceilings, not reservations. Hosted applications, database buffers, package installs and build tools all consume additional memory. A plugin-heavy WordPress site or several application servers may require more RAM. Avoid installing optional Docker and Redis packages unless needed. Use **Overview** to inspect memory, swap and processes before adding another runtime.
