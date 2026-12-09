# orbix build system -- cross-compiles ARMv7 artifacts for the RC400L.

CC_PKG := pkgsCross.armv7l-hf-multiplatform.pkgsStatic.stdenv.cc
CC := $(shell nix-build '<nixpkgs>' -A $(CC_PKG) --no-out-link 2>/dev/null)/bin/armv7l-unknown-linux-musleabihf-gcc
GO := $(shell nix-build '<nixpkgs>' -A go --no-out-link 2>/dev/null)/bin/go
CFLAGS := -O2 -static -Wall -Wextra
BUILD := build

# live device (default; override on the cmdline if needed)
DEVICE  := 192.168.1.1
NETNS   := rc400
SSH_KEY := /root/.ssh/rc400l-proxy
SSH     := ip netns exec $(NETNS) ssh -i $(SSH_KEY) -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes root@$(DEVICE)

CBINS := $(BUILD)/orbic-screens $(BUILD)/orbic-idled $(BUILD)/fbtest $(BUILD)/spiral
ALL   := $(CBINS) $(BUILD)/orbix-api $(BUILD)/qcmap_bridge

all: $(ALL)

$(BUILD):
	mkdir -p $@

# --- C binaries (screensaver, idle daemon, demos) ---
$(BUILD)/orbic-screens: screens/orbic-screens.c screens/vendor/qrcodegen/qrcodegen.c | $(BUILD)
	$(CC) $(CFLAGS) -I screens/vendor/qrcodegen -o $@ $^ -lm

$(BUILD)/orbic-idled: screens/orbic-idled.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $<

$(BUILD)/fbtest: screens/fbtest.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $<

$(BUILD)/spiral: screens/spiral.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $< -lm

# --- Go admin API server ---
$(BUILD)/orbix-api: $(wildcard backend/*.go backend/*/*.go) backend/go.mod | $(BUILD)
	cd backend && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../$(BUILD)/orbix-api .

# --- qcmap_bridge C++ helper (links against device's libqcmap_client.so) ---
# The build script keeps a sysroot of device libs; refresh it with
#   qcmap-bridge/bootstrap-sysroot.sh after a firmware update.
$(BUILD)/qcmap_bridge: qcmap-bridge/src/qcmap_bridge.cpp qcmap-bridge/src/qcmap_min.h qcmap-bridge/src/libcstart_shim.c | $(BUILD)
	cd qcmap-bridge && ./build.sh
	cp qcmap-bridge/build/qcmap_bridge $(BUILD)/qcmap_bridge

# --- pixel art demo set ---
pixelart:
	pixelart/gen-demo.py pixelart/assets

# --- deploy to live device over SSH ---
# Stops orbix-api + orbic-idled via pidfiles (not dropbear! our SSH session
# would die), overwrites binaries, pushes frontend, restarts via hacks.sh.
deploy: $(ALL)
	$(SSH) 'mkdir -p /data/hacks/bin /data/hacks/web /data/hacks/web/vendor'
	$(SSH) 'for s in orbix-api orbic-idled; do \
	    [ -f /data/hacks/var/$$s.pid ] && kill $$(cat /data/hacks/var/$$s.pid) 2>/dev/null; \
	    rm -f /data/hacks/var/$$s.pid; \
	  done; sleep 1'
	for b in orbic-screens orbic-idled fbtest spiral orbix-api qcmap_bridge; do \
	  $(SSH) "cat > /data/hacks/bin/$$b && chmod +x /data/hacks/bin/$$b" < $(BUILD)/$$b; \
	done
	$(SSH) 'cat > /data/hacks/web/index.html'  < frontend/index.html
	$(SSH) 'cat > /data/hacks/web/style.css'   < frontend/style.css
	$(SSH) 'cat > /data/hacks/web/app.mjs'     < frontend/app.mjs
	for f in frontend/vendor/*.mjs; do \
	  $(SSH) "cat > /data/hacks/web/vendor/$$(basename $$f)" < $$f; \
	done
	$(SSH) 'cat > /data/hacks/init/hacks.sh && chmod +x /data/hacks/init/hacks.sh' < init/hacks.sh
	$(SSH) '/data/hacks/init/hacks.sh start; sleep 1; /data/hacks/init/hacks.sh status'

clean:
	rm -rf $(BUILD)

.PHONY: all clean pixelart deploy
