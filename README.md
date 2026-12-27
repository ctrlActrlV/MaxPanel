<p align="center">
  <img src="internal/web/static/mark.svg" width="82" height="72" alt="">
</p>

<h1 align="center">MaxPanel</h1>

<p align="center">
  Host websites on your own Debian, Ubuntu or Raspberry Pi OS server.
</p>

<p align="center">
  <a href="https://github.com/ctrlActrlV/MaxPanel/releases/tag/v0.5.1">Get v0.5.1</a> ·
  <a href="INSTALL.md">Installation</a> ·
  <a href="HOSTING.md">Hosting guide</a> ·
  <a href="SECURITY.md">Security</a> ·
  <a href="LICENSE">MIT license</a>
</p>

MaxPanel sets up Nginx, Linux accounts and the services your websites need. You can deploy HTML, PHP, WordPress, Node.js and Python projects, or forward a domain to an existing HTTP application.

The dashboard runs from one Go binary. It needs no separate panel database, Docker daemon or JavaScript runtime. Install one copy per server.

> [!IMPORTANT]
> MaxPanel is for **one administrator managing trusted websites**. The panel runs as root. Use a dedicated management hostname and restrict TCP **8443** to your IP or a private network before installing. Keep SSH access available.

**[What’s new in v0.5.1](CHANGELOG.md#v051)** · [Install in one command](#install-in-one-command) · [Upgrade](INSTALL.md#upgrading-to-v051) · [Create a website](#publish-your-first-website)

[Check a website certificate](#check-a-website-certificate) or [recover panel access over SSH](INSTALL.md#if-the-panel-stops-opening).

Search by domain or alias with **Ctrl K** or **Command K**. Select **Manage** to open a website. You can bookmark its files, database, backups or logs and use Back to return to your filtered list.

![Websites in MaxPanel with six hosting types, search, status filters and Manage controls](docs/websites.png)

## Install in one command

Start with a fresh systemd server, working APT sources, `curl`, CA certificates and `sudo`. MaxPanel builds are available for AMD64, ARM64, ARMv7 and ARMv6. Website packages vary by OS and CPU.

Run this command over SSH to install **MaxPanel v0.5.1**. If you are already root, replace `sudo bash` with `bash`.

```sh
(f=$(mktemp /tmp/maxpanel.XXXXXXXX) && trap 'rm -f -- "$f"' EXIT && curl -q -fsSL --proto '=https' --proto-redir '=https' --max-time 90 --max-filesize 262144 https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.5.1/install.sh -o "$f" && echo "19922bf8ae4b882955f2c704124264a348f5ae28fd1c01ec2b06e09e4d5e9bf7  $f" | sha256sum -c --status - && sudo bash "$f")
```

The command checks the installer’s SHA-256 before running it with `sudo`. The installer selects the binary for your CPU, checks its digest and enables MaxPanel and Nginx. You can also [inspect the installer](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.5.1/install.sh) and [review the build attestations](https://github.com/ctrlActrlV/MaxPanel/attestations).

For an offline installation, download the [universal installer](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.5.1/maxpanel-v0.5.1.run) and compare its SHA-256 against the [checksums](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.5.1/SHA256SUMS.txt). Run the installer from its directory.

```sh
sudo bash maxpanel-v0.5.1.run
```

The offline installer defers Nginx until the first site. See [installation options](INSTALL.md) for a custom port, a loopback-only listener, SSH tunneling and upgrades.

### First sign-in

1. Open the HTTPS address printed by the installer, usually `https://SERVER_IP:8443`.
2. Compare the self-signed certificate fingerprint with the output of `sudo maxpanel-ctl info` over SSH. Stop if they differ.
3. Get the one-time setup token with `sudo maxpanel-ctl setup-token`. Create your administrator and choose a unique password of at least 12 characters.
4. Go to **Security → Set up authenticator**. After verification, wait for the next code before signing in.

If the panel won’t open, keep your SSH session open and run `sudo maxpanel-ctl doctor`. It checks local HTTPS and prints a tunnel command for your configured address and port. It leaves firewall rules unchanged.

## Publish your first website

1. Open **Websites → Add website**. Choose **PHP** for a PHP project or **Static HTML** for plain HTML, CSS and JavaScript.
2. Enter one primary domain, such as `shop.example.com`. A subdomain works on its own. Use **Add another domain** only if a second address should open the same website. Enter the full name, such as `store.example.com`.
3. Review the runtime, packages, database and HTTPS choices. Select **Create website**. You can set up the site before DNS is ready.
4. Open **Files** and replace the starter `index.php` or `index.html`. For a ZIP deployment, put the entry file at the archive root, upload the ZIP, select **Extract** and remove the archive afterward.
5. At your DNS provider, point each A record to the server’s public IPv4 address. Allow inbound TCP ports **80** and **443**. When all addresses point to this server, open **Domains → Enable HTTPS**. If issuance fails, correct DNS or reachability and retry on the saved website.

![PHP setup with one subdomain, a PHP version selector and a summary of packages, database and HTTPS](docs/add-website.png)

<details>
<summary>See the website picker, domain validation and phone layout</summary>

![Website type selection for static HTML, WordPress, PHP, Node.js, Python and reverse proxies](docs/website-types.png)

![An incomplete extra address highlighted beside a valid primary domain](docs/domain-error.png)

<p align="center">
  <img src="docs/phone-types.png" width="285" alt="Website types on a narrow phone screen">
  <img src="docs/phone-php.png" width="285" alt="PHP setup and the installation summary in the light theme">
</p>

</details>

### Choose a hosting type

| Type | What MaxPanel sets up | What you supply |
| --- | --- | --- |
| Static HTML | Nginx document root | `index.html`, CSS, JavaScript and assets |
| PHP | Dedicated on-demand PHP-FPM pool | PHP version, application files and optional database |
| WordPress | WordPress, PHP-FPM and a database | Site title, contact email and WordPress administrator |
| Node.js | Managed service behind Nginx | Entry file or `npm start`. Listen on `127.0.0.1` and `process.env.PORT` |
| Python | Virtual environment and Gunicorn | WSGI project, `requirements.txt` and an entry such as `app:application` |
| Reverse proxy | HTTP forwarding with WebSocket support | A local HTTP port for a service intended for public access |

For Node.js and Python, upload the project and choose **Install dependencies**. Check **Logs → Application log** if the app fails to start. For WordPress, enable HTTPS before entering credentials in WordPress admin.

The [hosting guide](HOSTING.md) covers aliases, runtime changes, databases, application logs, uploads, backups and recovery.

## Check a website certificate

Open **Websites → Manage → Domains** on an HTTPS site. Under **HTTPS certificate**, check which saved domains the certificate covers, when it expires and whether the Certbot renewal timer is active.

<p align="center">
  <img src="docs/certificate.png" width="73%" alt="Desktop Domains page showing a certificate that covers both saved domains and an active Certbot renewal timer">
  <img src="docs/certificate-warning-phone.png" width="21%" alt="Phone view warning that the certificate has expired and the renewal timer is inactive">
</p>

Opening this page reads the certificate on the server. Compare its expiry with the certificate visitors see in a browser. If renewal failed, check DNS and HTTP access for every domain before choosing **Run Certbot**. [Troubleshoot HTTPS](HOSTING.md)

## Running on 512 MiB

Start with static sites or a small proxy. The panel’s systemd unit limits it to 64 MiB and half of one CPU core. The operating system, databases and hosted applications consume additional memory. Check **Overview** before adding services.

In a Debian 13 VM with 512 MiB of RAM and no swap, the v0.5.1 panel used 14.5 MiB of resident memory at a checkpoint after a test certificate renewal. Peak usage and total server memory depend on your workload.

In an earlier ten-minute test with v0.5.0, a 512 MiB Debian container with swap disabled served 14,550 successful requests across six small sample sites while performing ten WordPress backups and database updates. The panel peaked at 20.8 MiB of resident memory during traffic. The container reached its memory limit including file cache, with no out-of-memory kills. It shared the host kernel and used a service fixture. Actual capacity depends on traffic, plugins and database size. [Test setup](tests/README.md)

## Maintenance

| Task | Command or screen |
| --- | --- |
| [Troubleshoot panel access](INSTALL.md#if-the-panel-stops-opening) | `sudo maxpanel-ctl doctor` |
| Check the service | `sudo maxpanel-ctl status` |
| Read recent logs | `sudo maxpanel-ctl logs` |
| Back up panel settings and credentials | Run `sudo maxpanel-ctl backup` in a private directory |
| Back up site files and databases | **Websites → Manage → Backups → Create backup** |
| Update a GitHub installation | Back up first, then run `sudo maxpanel-ctl update` |
| Recover administrator access | `sudo maxpanel-ctl reset-password` |

Keep backups encrypted off the server. The panel backup and website backups contain different data. Read [upgrade and recovery instructions](INSTALL.md) before updating. If you are upgrading from a version before v0.3.2, refresh the Nginx configuration for existing sites as described in the guide.

## Development

Use Linux, Go 1.26, Make, Python 3.10 or newer and ShellCheck. Start a development panel as an unprivileged user.

```sh
git clone https://github.com/ctrlActrlV/MaxPanel.git
cd MaxPanel
make vet test
make build
./bin/maxpanel --listen 127.0.0.1:8080 --data-dir ./data
```

In another shell in the same directory, run `./bin/maxpanel --data-dir ./data --setup-token` and open `http://127.0.0.1:8080`. This local mode supports monitoring and account controls. Test privileged website management on a disposable Linux system.

[Contribute](CONTRIBUTING.md) · [Run integration tests](tests/README.md) · [Release notes](CHANGELOG.md) · [Publish a release](RELEASING.md) · [Report a security issue privately](SECURITY.md)
