# MaxPanel release notes

## v0.5.1

- **Check HTTPS before requesting a certificate.** Open **Websites → Manage → Domains** to see the local certificate’s expiry, whether it covers every saved domain and whether the Certbot renewal timer is active. The page reads local information on demand. Use **Run Certbot** to contact the certificate authority.
- **Recover panel access over SSH.** Run `sudo maxpanel-ctl doctor` to check the service and verify local HTTPS. It prints an SSH tunnel command for your configured listener without changing firewall rules.
- These checks add no background service or runtime dependency. The panel retains its 64 MiB service limit.

[See the desktop and phone screenshots](https://github.com/ctrlActrlV/MaxPanel/blob/v0.5.1/README.md#check-a-website-certificate) · [Upgrade instructions](https://github.com/ctrlActrlV/MaxPanel/blob/v0.5.1/INSTALL.md#upgrading-to-v051)

Back up the panel and websites before upgrading. Keep SSH open and wait for active jobs to finish. No database migration is required.

## v0.5.0

- **Create a website on its own page.** Choose one of six types, enter a domain and review the runtime, packages, database and HTTPS settings before creating the site.
- **Start with one address.** A subdomain such as `shop.example.com` works on its own. Add up to 15 extra domains individually or paste a list. Errors identify the exact field. Duplicate names link to the existing website.
- **Resume setup.** Reopen Websites to check a running job. If a certificate request fails after creation, fix DNS and retry in Domains on the saved site.
- **Bookmark daily tasks.** Open the file editor, database import, backup recovery, service logs and activity history directly. Uploads report results per file. The editor warns before discarding unsaved changes.
- **Review changes before applying them.** Import and restore pages explain what will be replaced. Firewall and security pages explain rule scope and account recovery.
- **Upgrade in place.** The interface stays embedded in the Go executable. No new service or database migration is required. Hosting job errors retain their original text and now identify the affected field and optional zero-based alias index.

[See the new setup screens](https://github.com/ctrlActrlV/MaxPanel/blob/v0.5.0/README.md#publish-your-first-website)

## v0.4.0

- The new V1 dashboard opens on **Overview**. Check CPU, memory and disk usage alongside your websites. Use the arrow keys to inspect a reading or pause the chart.
- Press **Ctrl K** or **Command K** to find a website, alias or tool. Filter sites by status, or open **Databases** and **Backups** from the sidebar.
- Choose a hosting type in **Add website**. The form shows the fields for static HTML, WordPress, PHP, Node.js, Python or a reverse proxy.
- Switch between light and dark themes. On phones, use the navigation drawer to reach the same site and server tools.
- The new logo, icons and favicons ship in the Go binary. The update adds no service or runtime dependency and needs no database migration.

[See the dashboard](https://github.com/ctrlActrlV/MaxPanel/blob/v0.4.0/docs/overview.png) · [Add website](https://github.com/ctrlActrlV/MaxPanel/blob/v0.4.0/docs/add-website.png) · [Mobile view](https://github.com/ctrlActrlV/MaxPanel/blob/v0.4.0/docs/mobile.png)

## v0.3.3

- Website restores now keep the previous files until PHP reloads or the active Node.js or Python app starts listening. If startup fails, MaxPanel attempts to bring back the previous files, database tables and runtime.
- UFW now has up to 90 seconds to turn on or off on slower servers. The SSH and panel port checks still apply.
- New tests cover failed restores, memory use on a 512 MiB host and firewall changes under systemd. This update adds no runtime dependencies and uses the existing backup format.

## v0.3.2

- Authenticator codes are consumed once, including across restarts. Sign-in uses a host-only HTTPS cookie and keeps the account’s two-factor setting private.
- Private state ownership and website records are checked before use. File changes require POST. Replacements preserve private read permissions and duplicate ZIP paths are rejected.
- Updated Nginx templates restrict virtual hosts to configured names and deny common sensitive filenames. See [the upgrade steps](INSTALL.md) to refresh existing sites.
- GitHub release notes now include a checksum-pinned one-command installer. Updates check the installer digest and reject unintended publisher changes. Release workflows separate tests from publication and request provenance for public releases.
- Production packages include the security guide. There are no new runtime services or Go dependencies.

## v0.3.1

### Hosting reliability

- PHP and WordPress creation now respect the selected PHP version. MaxPanel waits for the new FPM socket before publishing. A failed reload while retiring the old pool now rolls the site back when the original pool is available.
- New WordPress installations and restores preserve group inheritance in the public content tree. Existing sites can use **Site → Repair file access**. The action creates a backup first. Review [the hosting guide](HOSTING.md) before using it.
- Database provisioning now confirms that the site account can use the local database socket. A failed check removes the provisional database and credentials.
- Website controls become busy as soon as a change is submitted. The installer and the updated maintenance CLI coordinate with website operations to avoid interrupting a backup, restore, upload or runtime change.

### Upgrade from v0.3.0

Allow the old version to finish its current operations before upgrading. Make a panel backup and download separate website backups. Install the new release, verify your existing sites, and review each site's PHP version. Earlier versions could have used a different version during creation. Existing choices remain in place until you change them. Use the WordPress repair action for affected websites only.

### Qualification

See [the test guide](tests/README.md) for reproducible Debian and Ubuntu checks, a private ACME authority, the small-memory lab and the emulated Linux guest. Use a private management address and trusted applications. The panel runs as a privileged service. Real certificate requests require public DNS and HTTP reachability.

## v0.3.0

Websites is now the first screen of the installed service. This release adds six hosting workflows, Nginx generation and validation, runtime selection, Linux site accounts, application services, local database provisioning, domain aliases, Certbot integration, file management, activity logs, site backups and restore. See [HOSTING.md](HOSTING.md) for operational limits.

### Upgrade from v0.2.0

Back up the existing panel with `sudo maxpanel-ctl backup`. Run the new installer from a trusted release. The administrator, TLS files and listener settings are reused. Existing web configurations are not imported. Review host resources, existing Nginx server names and open ports before provisioning new sites. Application packages remain installed if provisioning fails. The standalone package defers installing Nginx until needed.

### Qualification

A 512 MiB Debian 12 AMD64 guest with one emulated CPU, real systemd and no swap served uploaded HTML and PHP pages together through Nginx and PHP-FPM 8.2. The panel used 11.4 MiB of resident memory at that sample. Linux reported 347 MiB available. These are light-traffic measurements. Size production hosts for their applications, database, package installation and traffic.

A separate Debian lab exercised all six site types, PHP-FPM, WordPress, MariaDB, Node.js version switching and Python WSGI. After installing packages, a repeat under a 512 MiB container limit with swap disabled returned the expected responses from all six sites. The lab used real application processes, a service lifecycle fixture and a synthetic certificate. It tested HTTP challenge routing and a failed alias validation. The guest and container tests have different overhead.

Debian 12 and Ubuntu 24.04 container checks covered installer activation, update, rollback and removal. The ARM builds passed emulated HTTPS checks. Browser testing covered desktop and phone widths. Physical Raspberry Pi hardware, public ACME issuance, multiple live PHP versions and production traffic remain unverified. See [the test guide](tests/README.md) for details.

## v0.2.0

This release targets one administrator and one host per installation. Install a separate copy on each server.

### Installation and updates

- A portable offline installer and ZIP include AMD64, ARM64, ARMv7 and ARMv6 binaries. Online releases bind the installer to the publishing repository and tagged binary checksums.
- The installer creates its certificate locally, checks the installed version over TLS and attempts rollback on failed activation. It keeps the original listening address, port and TLS files on upgrade. It no longer opens UFW automatically.
- The local management tool supports backups, password recovery over standard input, authenticator reset and offline uninstall. Configuration and state remain on disk unless explicitly purged.

### Administration

- Initial setup requires a one-use token from the server. A new authenticator remains pending until the user verifies a code. Credential changes sign out all sessions.
- Five minutes of CPU and memory history, network rates, swap use, panel RSS and a process memory table are available in Overview.
- The service list includes state filters, journal inspection and confirmation before changes. Common critical units remain read only. UFW checks configured management ports before activation and compares the selected rule with its current number before deletion.

### Upgrading from v0.1.0

Back up /etc/maxpanel, /var/lib/maxpanel, the original binaries and the service unit before upgrading. Use the new installer directly. The old update command may still point to a template repository. Existing password hashes and authenticator keys remain usable. Set a new password to use the updated work factor. Check any existing firewall exposure separately. The v0.1 installer could have opened the panel port.

### Qualification

A Debian 12 AMD64 virtual machine with 512 MiB and one emulated CPU passed setup under real systemd, TLS verification, service and journal reads, recovery, reinstall and removal. Debian 12 and Ubuntu 24.04 container suites used simulated systemd and release downloads. ARM builds passed emulated HTTPS smoke checks. Test your hardware, firewall and network policy before production use. Physical Raspberry Pi boards, live UFW changes and GitHub publication were outside these checks.
