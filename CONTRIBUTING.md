# Contributing to MaxPanel

Open a focused pull request against main. Explain the change, affected systems, memory impact and tests you ran. Keep private security reports in the channel described in [SECURITY.md](SECURITY.md).

- Use a maintained Go 1.26 patch release, Make, Python 3.10+ and ShellCheck on Linux. Run `gofmt` on changed Go files, then `make vet test`.
- Keep the dashboard embedded and usable without an external build service. Explain new dependencies and their impact on a 512 MiB host.
- Use a new, private data directory for local development. Keep development listeners on loopback. Test hosting, installers and system configuration only on disposable infrastructure. Follow [tests/README.md](tests/README.md).
- Provide synthetic fixtures and a regression test. Keep service state, private keys, backups, real domains, credentials and customer data out of commits and logs.
- Review authentication, resource limits, error handling and rollback when changing privileged operations. Document any upgrade steps and compatibility limits.

By contributing, you agree to license your changes under the project's [MIT license](LICENSE).
