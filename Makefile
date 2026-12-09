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
ALL   := $(CBINS) $(BUILD)/orbix-api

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
$(BUILD)/orbix-api: backend/main.go backend/go.mod | $(BUILD)
	cd backend && GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 $(GO) build -ldflags="-s -w" -o ../$(BUILD)/orbix-api .

# --- pixel art demo set ---
pixelart:
	pixelart/gen-demo.py pixelart/assets

# --- deploy to live device over SSH ---
# Pushes binaries + the frontend tree under /data/hacks/.
deploy: $(ALL)
	$(SSH) 'mkdir -p /data/hacks/bin /data/hacks/web /data/hacks/web/vendor'
	# kill processes holding binaries open (EXCEPT dropbear -- we need SSH!)
	$(SSH) 'killall orbix-api orbic-idled orbic-screens 2>/dev/null; rm -f /data/hacks/var/orbix-api.pid /data/hacks/var/idled.pid; sleep 1'
	# binaries
	for b in $(notdir $(ALL)); do \
	  $(SSH) "cat > /data/hacks/bin/$$b && chmod +x /data/hacks/bin/$$b" < $(BUILD)/$$b; \
	done
	# frontend
	$(SSH) 'cat > /data/hacks/web/index.html'  < frontend/index.html
	$(SSH) 'cat > /data/hacks/web/style.css'   < frontend/style.css
	$(SSH) 'cat > /data/hacks/web/app.mjs'     < frontend/app.mjs
	for f in frontend/vendor/*.mjs; do \
	  $(SSH) "cat > /data/hacks/web/vendor/$$(basename $$f)" < $$f; \
	done
	# init script
	$(SSH) 'cat > /data/hacks/init/hacks.sh && chmod +x /data/hacks/init/hacks.sh' < init/hacks.sh
	$(SSH) '/data/hacks/init/hacks.sh restart; sleep 1; /data/hacks/init/hacks.sh status'

clean:
	rm -rf $(BUILD)

.PHONY: all clean pixelart deploy
