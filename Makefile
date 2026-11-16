.PHONY: build web test app server

# build makes kamar with its interface inside: the pages of web/, built first.
build: web
	go build -tags webui -o kamar ./cmd/kamar

web:
	cd web && pnpm install --frozen-lockfile && pnpm run build

test:
	go test ./...
	cd web && pnpm run check

VERSION ?= $(shell git describe --always --dirty --exclude='*')

# app makes the desktop app for Windows; it shows kamar serve's interface, so it needs no build of web/.
app:
	cd app && GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w -X main.version=$(VERSION)" -o build/bin/Kamar.exe .

# server makes kamar for a Linux server with its interface and the desktop app for Windows inside, which the apps
# download and update themselves from.
server: web app
	cp app/build/bin/Kamar.exe internal/desktop/Kamar.exe
	echo $(VERSION) > internal/desktop/version.txt
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags webui,desktop -trimpath -o build/kamar-linux-amd64 ./cmd/kamar
