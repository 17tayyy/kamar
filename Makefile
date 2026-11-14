.PHONY: build web test app

# build makes kamar with its interface inside: the pages of web/, built first.
build: web
	go build -tags webui -o kamar ./cmd/kamar

web:
	cd web && pnpm install --frozen-lockfile && pnpm run build

test:
	go test ./...
	cd web && pnpm run check

# app makes the desktop app for Windows; it shows kamar serve's interface, so it needs no build of web/.
app:
	cd app && GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o build/bin/Kamar.exe .
