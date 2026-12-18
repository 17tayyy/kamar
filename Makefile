VERSION ?= $(shell git describe --always --dirty --exclude='*')

.PHONY: build web ui test commits plugin-version app server dist release deploy icons

# build makes kamar with its interface inside: the pages of web/, and those of ui/ for /next/, built first.
build: web ui
	go build -tags webui -ldflags "-X main.release=$(VERSION)" -o kamar ./cmd/kamar

web:
	cd web && pnpm install --frozen-lockfile && VITE_KAMAR_VERSION=$(VERSION) pnpm run build

ui:
	cd ui && pnpm install --frozen-lockfile && pnpm run build

# test runs what .github/workflows/ci.yml runs.
test:
	go vet ./...
	go test ./...
	cd web && pnpm install --frozen-lockfile && pnpm run check && pnpm test
	cd ui && pnpm install --frozen-lockfile && pnpm check
	go run ./scripts/pluginversion $(BASE)
	go run ./scripts/commits $(BASE)
	$(MAKE) app
	cd app && GOWORK=off go test $$(GOWORK=off go list ./... | grep -v '^github.com/17tayyy/kamar/app$$')

# plugin-version fails when plugin/ changed against BASE (origin/main if not given) and the plugin's version did not grow.
BASE ?= origin/main
plugin-version:
	go run ./scripts/pluginversion $(BASE)

# commits fails when a commit since BASE is not type(scope): description, the repository's convention.
commits:
	go run ./scripts/commits $(BASE)

# icons makes every icon of the web and the desktop app from scripts/icons/icon.svg and icon-small.svg.
icons:
	go run ./scripts/icons

# app makes the desktop app for Windows; it shows kamar serve's interface, so it needs no build of web/. Wails drops
# the messages a page posts that are not file drops when WebView2 can attach objects to them, as recent runtimes can;
# app/patches/wails-raw-messages.patch passes them on, in a copy of Wails under app/build that a go.work uses.
# The module cache may lack Wails, and go list then names no folder: it is downloaded first, and an empty folder
# stops the build before cp copies from /.
WAILS_DIR = cd app && GOWORK=off go mod download github.com/wailsapp/wails/v3 && \
	GOWORK=off go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3
app:
	$(eval WAILS := $(shell $(WAILS_DIR)))
	@test -n "$(WAILS)" || { echo "app: cannot find Wails in Go's module cache; see the error above, or run" \
		"'cd app && GOWORK=off go mod download github.com/wailsapp/wails/v3'" >&2; exit 1; }
	rm -rf app/build/wails && mkdir -p app/build/wails
	cp -r $(WAILS)/go.mod $(WAILS)/go.sum $(WAILS)/pkg $(WAILS)/internal app/build/wails/
	chmod -R u+w app/build/wails
	patch -s -d app/build/wails -p1 < app/patches/wails-raw-messages.patch
	printf 'go 1.27\n\nuse ..\n\nreplace github.com/wailsapp/wails/v3 => ./wails\n' > app/build/go.work
	cd app && GOWORK=$(CURDIR)/app/build/go.work GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w -X main.version=$(VERSION)" -o build/bin/Kamar.exe .

# server makes kamar for a Linux server with its interface and the desktop app for Windows inside, which the apps
# download and update themselves from.
server: web ui app dist
	cp app/build/bin/Kamar.exe internal/desktop/Kamar.exe
	echo $(VERSION) > internal/desktop/version.txt
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags webui,desktop -trimpath -ldflags "-X main.release=$(VERSION)" -o build/kamar-linux-amd64 ./cmd/kamar

# dist makes kamar for the user's other computers, macOS and Linux on ARM, which the server serves to the command
# that connects one and to their updates; the deploy puts them in the server's data folder, under dist/.
DIST = darwin/arm64 darwin/amd64 linux/arm64
dist:
	mkdir -p build/dist
	for p in $(DIST); do \
		CGO_ENABLED=0 GOOS=$${p%/*} GOARCH=$${p#*/} go build -trimpath -ldflags "-s -w -X main.release=$(VERSION)" \
			-o build/dist/kamar-$${p%/*}-$${p#*/} ./cmd/kamar || exit 1; \
	done

# release makes what a release of kamar publishes, in build/release: kamar with its interface inside for each system
# install.sh installs on, and their SHA256SUMS, which .github/workflows/release.yml signs. Its first line, a comment
# that sha256sum -c skips, names the version, so that the signature ties the checksums to it.
RELEASE = linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
release: web ui
	rm -rf build/release && mkdir -p build/release
	for p in $(RELEASE); do \
		CGO_ENABLED=0 GOOS=$${p%/*} GOARCH=$${p#*/} go build -tags webui -trimpath -ldflags "-s -w -X main.release=$(VERSION)" \
			-o build/release/kamar-$${p%/*}-$${p#*/} ./cmd/kamar || exit 1; \
	done
	cd build/release && { echo "# kamar $(VERSION)"; sha256sum kamar-*; } > SHA256SUMS && sha256sum --strict -c SHA256SUMS

# deploy builds kamar from a clean, tested tree and installs it on the server KAMAR_DEPLOY_SSH names (an ssh
# destination), refusing while tasks run: WAIT=1 pauses the queue and deploys once they end, FORCE=1 does not look.
deploy:
	KAMAR_DEPLOY_SSH="$(KAMAR_DEPLOY_SSH)" WAIT="$(WAIT)" FORCE="$(FORCE)" sh scripts/deploy.sh
