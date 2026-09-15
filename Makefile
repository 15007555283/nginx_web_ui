.PHONY: frontend backend build test clean

web/node_modules/.installed: web/package.json web/package-lock.json
	cd web && npm ci --prefer-offline --no-audit --no-fund
	touch $@

frontend: web/node_modules/.installed
	cd web && npm run build

backend:
	@test -f web/dist/index.html || (echo '请先运行 make frontend' && exit 1)
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o nginx_web_ui .

build: frontend
	$(MAKE) backend

test: frontend
	go vet ./...
	go test ./...
	go test -race ./...

clean:
	rm -f nginx_web_ui server
	rm -rf web/dist build
