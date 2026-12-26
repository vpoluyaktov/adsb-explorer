# Development

A Go server with the web page built in, and Debian's `dump1090-mutability` as decoder. The design and the API are in [ARCHITECTURE.md](../ARCHITECTURE.md).

```text
antenna -> dongle -> dump1090-mutability -> aircraft.json -> adsb-explorer -> browser
```

In Docker, one container runs both, and the app starts the decoder itself. Without Docker, they are two [systemd services](systemd.md).

## Build and test

```sh
make build     # web page, then bin/adsb-explorer
make web-build # only the web page, into web/dist
make run       # build, then run with ./config.dev.json
make check     # gofmt, vet, golangci-lint, Go and web tests
make test-web  # only the web tests
make licenses  # THIRD_PARTY_LICENSES.md, after changing a dependency
make cross     # linux amd64, arm64 and armv7 binaries in bin/
```

You need Go at the version in `go.mod` or newer and Node.js 20.19 or newer. `make lint` needs golangci-lint v2; CI uses v2.15.0. The web page is Vue 3 and Vite, with sources in `web/src`. The Go code builds and tests without Node, but then the server only reports that the web page was not built.

`make run` uses its own config so that it does not touch an installed service. Copy `config.example.json` to `config.dev.json` first, and change the port in `listen` if 8095 is taken. State goes to `./data`, including `initial-password.txt`.

## Docker from source

`compose.yaml` in the repository root builds the image as `adsb-explorer:local`:

```sh
cp .env.example .env
mkdir -p data && sudo chown 10001:10001 data
docker compose up -d --build
```

`deploy/compose.yaml` runs the published image instead. Apart from the image, both files must stay the same; CI checks that.

## CI and releases

Every pull request and every push to `main` runs all tests and builds the image for amd64, arm64 and arm/v7. After the tests pass, pushes also publish it to `ghcr.io/vpoluyaktov/adsb-explorer`:

| Push | Image tags |
|---|---|
| to `main` | `edge`, `sha-<commit>` |
| tag `v1.2.3` | `1.2.3`, `latest` |
| tag `v1.2.3-rc1` | `1.2.3-rc1` |

Pull requests never publish. Tags need all three numbers.
