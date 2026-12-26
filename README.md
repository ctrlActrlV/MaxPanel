<p align="center">
  <img src="internal/web/static/mark.svg" width="72" height="72" alt="">
</p>

<h1 align="center">MaxPanel</h1>

<p align="center">
  Host websites on your own Debian, Ubuntu or Raspberry Pi OS server.
</p>

<p align="center">
  <a href="https://github.com/ctrlActrlV/MaxPanel/releases/tag/v0.3.3">Get v0.3.3</a> ·
  <a href="INSTALL.md">Installation</a> ·
  <a href="HOSTING.md">Hosting guide</a> ·
  <a href="SECURITY.md">Security</a> ·
  <a href="LICENSE">MIT license</a>
</p>

MaxPanel sets up Nginx, Linux accounts and the services your websites need. You can deploy HTML, PHP, WordPress, Node.js and Python projects, or forward a domain to an existing HTTP application.

The dashboard runs from one Go binary. It needs no separate panel database, Docker daemon or JavaScript runtime. Install one copy per server.

> [!IMPORTANT]
> MaxPanel is for **one administrator managing trusted websites**. The panel runs as root. Use a dedicated management hostname and restrict TCP **8443** to your IP or a private network before installing. Keep SSH access available.

[MaxPanel v0.3.3](CHANGELOG.md#v033) keeps the previous files until the restored application starts and gives UFW more time to apply changes on slower servers. [Read the upgrade steps](INSTALL.md#upgrading-to-v033) before updating an existing server.

## Install in one command

Start with a fresh systemd server, working APT sources, `curl`, CA certificates and `sudo`. MaxPanel builds are available for AMD64, ARM64, ARMv7 and ARMv6. Website packages vary by OS and CPU.

Run this command over SSH to install **MaxPanel v0.3.3**. If you are already root, replace `sudo bash` with `bash`.

```sh
(f=$(mktemp /tmp/maxpanel.XXXXXXXX) && trap 'rm -f -- "$f"' EXIT && curl -q -fsSL --proto '=https' --proto-redir '=https' --max-time 90 --max-filesize 262144 https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.3.3/install.sh -o "$f" && echo "4f5838cd68d3ab82edfc274b2f807235f3d8e9fa85d8a538bac84cbed3511ea8  $f" | sha256sum -c --status - && sudo bash "$f")
```

The command checks the installer’s SHA-256 before running it with `sudo`. The installer selects the binary for your CPU, checks its digest and enables MaxPanel and Nginx. You can also [inspect the installer](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.3.3/install.sh) and [review the build attestations](https://github.com/ctrlActrlV/MaxPanel/attestations).

For an offline installation, download the [universal installer](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.3.3/maxpanel-v0.3.3.run) and compare its SHA-256 against the [checksums](https://github.com/ctrlActrlV/MaxPanel/releases/download/v0.3.3/SHA256SUMS.txt). Run the installer from its directory.

```sh
sudo bash maxpanel-v0.3.3.run
```

The offline installer defers Nginx until the first site. See [installation options](INSTALL.md) for a custom port, a loopback-only listener, SSH tunneling and upgrades.

### First sign-in

1. Open the HTTPS address printed by the installer, usually `https://SERVER_IP:8443`.
2. Compare the self-signed certificate fingerprint with the output of `sudo maxpanel-ctl info` over SSH. Stop if they differ.
3. Get the one-time setup token with `sudo maxpanel-ctl setup-token`. Create your administrator and choose a unique password of at least 12 characters.
4. Go to **Security → Set up authenticator**. After verification, wait for the next code before signing in.

## Publish your first website

![MaxPanel Add website screen with the six hosting choices, domain fields, database and certificate options](docs/add-website.png)

1. Point your domain’s DNS A record to the server’s public IPv4 address. Do the same for each alias. Allow inbound TCP ports **80** and **443** for public websites.
2. Choose **Websites → Add website → Static HTML**. Enter your domain without a scheme or path. Add any aliases, then select **Create website**.
3. Open **Manage → Files** and replace `index.html` with your page. You can also upload a ZIP with the entry file at its root, select **Extract** and remove the archive afterward.
4. When all names resolve to the server, choose **Domains → Enable HTTPS**. Enter a contact email and check that the site loads over HTTPS.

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

## Running on 512 MiB

Start with static sites or a small proxy. The panel’s systemd unit limits it to 64 MiB and half of one CPU core. The operating system, databases and hosted applications consume additional memory. Check **Overview** before adding services.

In a 512 MiB Debian 12 guest with real systemd and Nginx, MaxPanel used about 9 MiB of resident memory after a site backup. A separate 512 MiB container served all six hosting types during a short synthetic test. Actual capacity depends on your sites, extensions and traffic. ARM builds were checked under emulation.

## Maintenance

| Task | Command or screen |
| --- | --- |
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
