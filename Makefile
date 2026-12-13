.PHONY: ci vet test build zip clean docs site-install site-dev site-build docs-version changelog

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DIST    := dist

ci:
	cd ci && dagger run go run . --ci --version=$(VERSION) --output=../$(DIST)

vet:
	cd ci && dagger run go run . --vet --version=$(VERSION)

test:
	cd ci && dagger run go run . --test --version=$(VERSION)

build:
	cd ci && dagger run go run . --build --version=$(VERSION) --output=../$(DIST)

zip: build
	@cd $(DIST) && for f in nim-*; do \
		[ -f "$${f}.zip" ] && continue; \
		chmod +x "$$f"; \
		zip "$${f}.zip" "$$f"; \
		echo " ✓ $${f}.zip"; \
	done

# Regenerate the reference docs (site/) from the Go source.
docs:
	go run ./tools/docgen

# Docs site (Docusaurus in site/).
site-install:
	cd site && npm ci

site-dev:
	cd site && npm run start

site-build:
	cd site && npm run build

# Snapshot the docs for a release minor, e.g. make docs-version V=0.25.
# A patch release retakes the snapshot of its minor.
docs-version:
	@test -n "$(V)" || { echo "usage: make docs-version V=0.25"; exit 1; }
	cd site && rm -rf versioned_docs/version-$(V) versioned_sidebars/version-$(V)-sidebars.json && \
		node -e 'const f="versions.json",fs=require("fs");if(fs.existsSync(f))fs.writeFileSync(f,JSON.stringify(JSON.parse(fs.readFileSync(f)).filter(v=>v!==process.argv[1]),null,2)+"\n")' $(V) && \
		npx docusaurus docs:version $(V) && \
		mkdir -p static/schema/v$(V) && cp static/schema/manifest.schema.json static/schema/v$(V)/

clean:
	rm -rf $(DIST)

# Regenerate CHANGELOG.md. For a release: make changelog TAG=v0.25.0 MSG_FILE=notes.txt
# (the same file is the annotated tag message: git tag -a v0.25.0 -F notes.txt).
changelog:
	git cliff $(if $(TAG),--tag $(TAG)) $(if $(MSG_FILE),--with-tag-message "$$(cat $(MSG_FILE))") -o CHANGELOG.md
