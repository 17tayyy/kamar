VERSION ?= $(shell git describe --always --dirty --exclude='*')

.PHONY: build web test app server

# build makes kamar with its interface inside: the pages of web/, built first.
build: web
	go build -tags webui -ldflags "-X main.release=$(VERSION)" -o kamar ./cmd/kamar

web:
	cd web && pnpm install --frozen-lockfile && VITE_KAMAR_VERSION=$(VERSION) pnpm run build

test:
	go test ./...
	cd web && pnpm run check


# app makes the desktop app for Windows; it shows kamar serve's interface, so it needs no build of web/. Wails drops
# the messages a page posts that are not file drops when WebView2 can attach objects to them, as recent runtimes can;
# app/patches/wails-raw-messages.patch passes them on, in a copy of Wails under app/build that a go.work uses.
WAILS = $(shell cd app && GOWORK=off go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3)
app:
	rm -rf app/build/wails && mkdir -p app/build/wails
	cp -r $(WAILS)/go.mod $(WAILS)/go.sum $(WAILS)/pkg $(WAILS)/internal app/build/wails/
	chmod -R u+w app/build/wails
	patch -s -d app/build/wails -p1 < app/patches/wails-raw-messages.patch
	printf 'go 1.27\n\nuse ..\n\nreplace github.com/wailsapp/wails/v3 => ./wails\n' > app/build/go.work
	cd app && GOWORK=$(CURDIR)/app/build/go.work GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w -X main.version=$(VERSION)" -o build/bin/Kamar.exe .

# server makes kamar for a Linux server with its interface and the desktop app for Windows inside, which the apps
# download and update themselves from.
server: web app
	cp app/build/bin/Kamar.exe internal/desktop/Kamar.exe
	echo $(VERSION) > internal/desktop/version.txt
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags webui,desktop -trimpath -ldflags "-X main.release=$(VERSION)" -o build/kamar-linux-amd64 ./cmd/kamar
