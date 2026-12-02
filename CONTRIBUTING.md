# Contributing

Thanks for your interest in Piece Control! Bug reports, ideas and pull requests are welcome.

## Reporting bugs and ideas

[Open an issue](https://github.com/joaovictor3g/piece-control/issues/new) with what you expected, what happened, your Windows version and phone browser, and
the relevant lines from the log (tray → **Ver log**). For security problems, follow [SECURITY.md](SECURITY.md)
instead.

## Pull requests

1. For anything bigger than a small fix, open an issue first so we can agree on the approach.
2. Set up the project with the [development guide](docs/development.md). On macOS/Linux the server runs in
   simulation mode, which is enough for most UI and server work.
3. Keep changes focused, and add or update tests in `server/` for behavior changes, especially anything touching
   authentication, pairing or network checks.
4. Before pushing, run:
   ```sh
   cd server && go vet ./... && GOOS=windows go vet ./... && go test -race ./...
   cd ../web && pnpm build
   ```
5. Update the docs in `docs/` when you change behavior users can see.

## Conventions

- **UI text is Portuguese (pt-BR)**; code, comments, commit messages and docs are English.
- **Styling**: Tailwind CSS v4 (configured in CSS, no `tailwind.config.js`).
- **Security first**: no new network-facing endpoints without authentication and the existing network checks; no
  third-party requests from the phone or PC pages; no telemetry.
- **Dependencies**: keep them few. Every new one is a supply-chain risk for software that controls a PC.

By contributing, you agree your contributions are licensed under the [MIT License](LICENSE).
