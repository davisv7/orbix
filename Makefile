# orbix build system -- cross-compiles ARMv7 static binaries for the RC400L.
# All binaries land in build/. Pushing to the device uses host/push-file.sh.

CC_PKG := pkgsCross.armv7l-hf-multiplatform.pkgsStatic.stdenv.cc
CC := $(shell nix-build '<nixpkgs>' -A $(CC_PKG) --no-out-link 2>/dev/null)/bin/armv7l-unknown-linux-musleabihf-gcc
CFLAGS := -O2 -static -Wall -Wextra
BUILD := build

BINS := $(BUILD)/orbic-screens $(BUILD)/orbic-idled $(BUILD)/fbtest $(BUILD)/spiral

all: $(BINS)
$(BUILD):
	mkdir -p $@

$(BUILD)/orbic-screens: screens/orbic-screens.c screens/vendor/qrcodegen/qrcodegen.c | $(BUILD)
	$(CC) $(CFLAGS) -I screens/vendor/qrcodegen -o $@ $^ -lm

$(BUILD)/orbic-idled: screens/orbic-idled.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $<

$(BUILD)/fbtest: screens/fbtest.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $<

$(BUILD)/spiral: screens/spiral.c | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $< -lm

pixelart:
	pixelart/gen-demo.py pixelart/assets

clean:
	rm -rf $(BUILD)

.PHONY: all clean pixelart
