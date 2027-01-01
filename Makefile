VERSION := $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
TAGS    := production
LDFLAGS := -s -w
APP     := build/GeekTerm.app
# Signed outside the project: Finder and iCloud add metadata to files in
# Documents, and codesign refuses to sign a bundle that has any.
STAGE   := $(or $(TMPDIR),/tmp)/geekterm-stage
ifeq ($(shell uname),Darwin)
export MACOSX_DEPLOYMENT_TARGET := 13.0
export CGO_CFLAGS  := -O2 -mmacosx-version-min=13.0
export CGO_LDFLAGS := -mmacosx-version-min=13.0
endif

WAILS   := go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0

.PHONY: all deps notices sbom scan frontend app dmg pkg windows windows-resources icon test test-go test-frontend bench vet lab lab-down check fix ci
all: app

deps:
	cd frontend && npm ci --ignore-scripts

frontend:
	cd frontend && npm run build
	@touch frontend/dist/.gitkeep

# Licences of the libraries inside the program; the packages carry them.
notices:
	mkdir -p build
	go run ./packaging/notices > build/THIRD-PARTY-LICENSES.txt

# Bills of materials (CycloneDX), one for the core and one for the interface.
sbom:
	mkdir -p build
	go run github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0 app -json -licenses -main cmd/desktop -output build/GeekTerm-$(VERSION)-core.cdx.json .
	cd frontend && npm sbom --sbom-format cyclonedx --omit=dev > ../build/GeekTerm-$(VERSION)-interface.cdx.json

# Known vulnerabilities in code that the program really calls.
scan:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./cmd/... ./internal/... ./packaging/...
	cd frontend && npm audit --omit=dev

# macOS application bundle for Apple silicon and Intel. Ad-hoc signed only;
# distribution needs a Developer ID certificate and notarization.
app: frontend notices
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	for a in arm64 amd64; do CGO_ENABLED=1 GOARCH=$$a go build -trimpath -tags $(TAGS) -ldflags "$(LDFLAGS)" -o build/GeekTerm-$$a ./cmd/desktop || exit 1; done
	lipo -create build/GeekTerm-arm64 build/GeekTerm-amd64 -output $(APP)/Contents/MacOS/GeekTerm
	sed 's/@VERSION@/$(VERSION)/' packaging/macos/Info.plist > $(APP)/Contents/Info.plist
	cp packaging/macos/GeekTerm.icns LICENSE build/THIRD-PARTY-LICENSES.txt $(APP)/Contents/Resources/
	mkdir -p $(STAGE)
	ditto --noextattr --noqtn $(APP) $(STAGE)/GeekTerm.app
	xattr -cr $(STAGE)/GeekTerm.app
	codesign --force --options runtime --sign - $(STAGE)/GeekTerm.app
	ditto --noextattr --noqtn $(STAGE)/GeekTerm.app $(APP)

# Put together outside the project: a synchronised folder adds Finder data,
# which breaks the signature.
dmg: app
	mkdir -p build
	rm -rf $(STAGE)-dmg
	mkdir -p $(STAGE)-dmg
	ditto $(STAGE)/GeekTerm.app $(STAGE)-dmg/GeekTerm.app
	codesign --verify --deep --strict $(STAGE)-dmg/GeekTerm.app
	ln -sfn /Applications $(STAGE)-dmg/Applications
	hdiutil create -quiet -ov -volname GeekTerm -srcfolder $(STAGE)-dmg -format UDZO build/GeekTerm-$(VERSION).dmg
	ditto -c -k --norsrc --noextattr --keepParent $(STAGE)-dmg/GeekTerm.app build/GeekTerm-$(VERSION)-macos.zip

# For work Macs that are managed: it goes in /Applications for everybody. The
# application may not be moved to where another copy happens to be.
pkg: dmg
	rm -rf $(STAGE)-pkg
	mkdir -p $(STAGE)-pkg/root
	ditto $(STAGE)/GeekTerm.app $(STAGE)-pkg/root/GeekTerm.app
	pkgbuild --quiet --analyze --root $(STAGE)-pkg/root $(STAGE)-pkg/parts.plist
	plutil -replace 0.BundleIsRelocatable -bool NO $(STAGE)-pkg/parts.plist
	pkgbuild --quiet --root $(STAGE)-pkg/root --component-plist $(STAGE)-pkg/parts.plist --install-location /Applications --identifier io.github.geekterm.desktop --version $(VERSION) $(STAGE)-pkg/GeekTerm.pkg
	cp LICENSE $(STAGE)-pkg/LICENSE.txt
	productbuild --quiet --distribution packaging/macos/distribution.xml --resources $(STAGE)-pkg --package-path $(STAGE)-pkg build/GeekTerm-$(VERSION).pkg

# Windows programs for both architectures; they can be built on any system.
windows: frontend notices windows-resources
	for a in amd64 arm64; do CGO_ENABLED=0 GOOS=windows GOARCH=$$a go build -trimpath -tags $(TAGS) -ldflags "$(LDFLAGS) -H windowsgui" -o build/windows/$$a/GeekTerm.exe ./cmd/desktop || exit 1; done

# Icon, version and manifest. The Go linker picks up *_windows_<arch>.syso.
windows-resources:
	mkdir -p build/windows
	for f in info.json app.manifest; do sed 's/@VERSION@/$(VERSION)/g' packaging/windows/$$f > build/windows/$$f || exit 1; done
	for a in amd64 arm64; do $(WAILS) generate syso -arch $$a -icon packaging/windows/GeekTerm.ico -manifest build/windows/app.manifest -info build/windows/info.json -out cmd/desktop/geekterm_windows_$$a.syso || exit 1; done

icon:
	mkdir -p build/GeekTerm.iconset
	sips -s format png assets/icon.svg --out build/icon.png >/dev/null
	for s in 16 32 128 256 512; do \
	  sips -z $$s $$s build/icon.png --out build/GeekTerm.iconset/icon_$${s}x$${s}.png >/dev/null; \
	  d=$$((s*2)); sips -z $$d $$d build/icon.png --out build/GeekTerm.iconset/icon_$${s}x$${s}@2x.png >/dev/null; done
	iconutil -c icns build/GeekTerm.iconset -o packaging/macos/GeekTerm.icns
	$(WAILS) generate icons -input build/icon.png -windowsfilename packaging/windows/GeekTerm.ico -macfilename build/unused.icns

vet:
	go vet ./cmd/... ./internal/... ./packaging/...
test-go:
	go test -race ./internal/...
test-frontend:
	cd frontend && npm run typecheck && npm test
	cd relay && npm test
test: vet test-go test-frontend
bench:
	go test -run xxx -bench . ./internal/sessions
	GEEKTERM_SCALE=1 go test -count=1 -run TestScale -v ./internal/terminal

# Tests against OpenSSH, Dropbear, lrzsz, telnetd and TFTP clients in local
# containers. The password is new each time and is never written down.
#
# On Linux the proxy of Docker stands still at the first urgent byte, which a
# Telnet server sends when it throws output away. The address of the container
# can be reached there, so Telnet goes straight to it.
LAB := docker compose -f test/lab/compose.yaml
lab:
	@export LAB_PASSWORD=$$(openssl rand -hex 16) && \
	$(LAB) up -d --build --force-recreate --wait && \
	mkdir -p build/lab && \
	CGO_ENABLED=0 GOOS=linux go test -c -o build/lab/tftp.test ./internal/tftp && \
	$(LAB) cp build/lab/tftp.test server:/tmp/tftp.test && \
	$(LAB) exec -T -e LAB_TFTP=1 -w /tmp server ./tftp.test -test.run 'Lab|AddressAsked' && \
	CGO_ENABLED=0 GOOS=linux go test -c -o build/lab/nettools.test ./internal/nettools && \
	$(LAB) cp build/lab/nettools.test way:/tmp/nettools.test && \
	$(LAB) exec -T way sh /way.sh run /tmp/nettools.test -test.run LabWay && \
	if [ "$$(uname)" = Linux ]; then export LAB_TELNET=$$(docker inspect -f '{{(index .NetworkSettings.Networks "geekterm-lab_outside").IPAddress}}' $$($(LAB) ps -q small)); fi && \
	SSH_AUTH_SOCK= go test -count=1 -parallel 8 -run $${RUN:-Lab} ./internal/app

lab-down:
	LAB_PASSWORD=x $(LAB) down

# What the job "check" of GitHub does, and what puts right the parts of it that
# a program can.
check:
	sh .github/scripts/check.sh
fix:
	gofmt -w cmd internal packaging

# The jobs "check" and "linux" in a container, without rights on this computer:
# it gets a copy of what git knows, and nothing else.
ci:
	sh test/ci/run.sh
