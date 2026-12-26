VERSION := $(shell sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
TAGS    := production
LDFLAGS := -s -w
APP     := build/GeekTerm.app
# Signed outside the project: Finder and iCloud add metadata to files in
# Documents, and codesign refuses to sign a bundle that has any.
STAGE   := $(or $(TMPDIR),/tmp)/geekterm-stage
export MACOSX_DEPLOYMENT_TARGET := 13.0
export CGO_CFLAGS  := -O2 -mmacosx-version-min=13.0
export CGO_LDFLAGS := -mmacosx-version-min=13.0

.PHONY: all deps frontend app dmg icon test test-go test-frontend bench vet
all: app

deps:
	cd frontend && npm ci --ignore-scripts

frontend:
	cd frontend && npm run build
	@touch frontend/dist/.gitkeep

# macOS application bundle for the current architecture. Ad-hoc signed only;
# distribution needs a Developer ID certificate and notarization.
app: frontend
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	go build -trimpath -tags $(TAGS) -ldflags "$(LDFLAGS)" -o $(APP)/Contents/MacOS/GeekTerm ./cmd/desktop
	sed 's/@VERSION@/$(VERSION)/' packaging/macos/Info.plist > $(APP)/Contents/Info.plist
	cp packaging/macos/GeekTerm.icns $(APP)/Contents/Resources/
	mkdir -p $(STAGE)
	ditto --noextattr --noqtn $(APP) $(STAGE)/GeekTerm.app
	xattr -cr $(STAGE)/GeekTerm.app
	codesign --force --options runtime --sign - $(STAGE)/GeekTerm.app
	ditto --noextattr --noqtn $(STAGE)/GeekTerm.app $(APP)

dmg: app
	mkdir -p build/dmg
	ditto $(STAGE)/GeekTerm.app build/dmg/GeekTerm.app
	ln -sfn /Applications build/dmg/Applications
	hdiutil create -quiet -ov -volname GeekTerm -srcfolder build/dmg -format UDZO build/GeekTerm-$(VERSION).dmg

icon:
	mkdir -p build/GeekTerm.iconset
	sips -s format png assets/icon.svg --out build/icon.png >/dev/null
	for s in 16 32 128 256 512; do \
	  sips -z $$s $$s build/icon.png --out build/GeekTerm.iconset/icon_$${s}x$${s}.png >/dev/null; \
	  d=$$((s*2)); sips -z $$d $$d build/icon.png --out build/GeekTerm.iconset/icon_$${s}x$${s}@2x.png >/dev/null; done
	iconutil -c icns build/GeekTerm.iconset -o packaging/macos/GeekTerm.icns

vet:
	go vet ./...
test-go:
	go test -race ./internal/...
test-frontend:
	cd frontend && npm run typecheck && npm test
test: vet test-go test-frontend
bench:
	go test -run xxx -bench . ./internal/sessions
