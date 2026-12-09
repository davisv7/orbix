// qcmap_bridge -- thin ARMv7 helper that invokes QCMAP_Client methods
// on the device. Communicates with orbix-api via argv (one call per
// invocation) and emits a one-line JSON result on stdout. Single-use
// per exec; we rely on QCMAP_Client's constructor to connect to qmuxd
// and tear down cleanly on exit.
#include "qcmap_min.h"
#include <cstdio>
#include <cstring>
#include <unistd.h>

// Pin __libc_start_main to GLIBC_2.4 so the binary runs on the device's
// 2.22 libc. GCC 14 defaults to referencing the 2.34 symbol; the older
// one has an identical ABI for our purposes.
__asm__(".symver __libc_start_main,__libc_start_main@GLIBC_2.4");

static void silent_ind_cb(qmi_client_struct*, uint32_t, void*, uint32_t, void*) {
	// We don't subscribe to any indications; this is a no-op so the
	// constructor has something non-null to install.
}

int main(int argc, char** argv) {
	if (argc < 2) {
		fprintf(stderr, "usage: %s <command> [args]\n", argv[0]);
		return 2;
	}
	const char* cmd = argv[1];

	// Smoke test: don't touch QCMAP_Client. Helps isolate whether the
	// segfault is in crt / basic libc or in the QCMAP constructor.
	if (!strcmp(cmd, "ping")) {
		printf("{\"ok\":true,\"msg\":\"pong\"}\n");
		return 0;
	}

	QCMAP_Client c(silent_ind_cb);
	qmi_error_type_v01 err = QMI_ERR_PLACEHOLDER;
	int rc = 0;

	if (!strcmp(cmd, "get-roaming")) {
		uint8_t allowed = 0;
		rc = c.GetRoaming(&allowed, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"allowed\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err, allowed);
	} else if (!strcmp(cmd, "set-roaming")) {
		if (argc < 3) { fprintf(stderr, "set-roaming <0|1>\n"); return 2; }
		// Avoid atoi (pulls in __isoc23_strtol from GLIBC_2.38); hand-parse the bool.
		uint8_t want = (argv[2][0] == '1' ? 1 : 0);
		rc = c.SetRoaming(want, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err);
	} else if (!strcmp(cmd, "get-firewall")) {
		uint8_t en = 0, pkts = 0;
		rc = c.GetFirewall(&en, &pkts, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"enabled\":%u,\"pktsAllowed\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err, en, pkts);
	} else if (!strcmp(cmd, "get-wwan-status")) {
		qcmap_msgr_wwan_status_enum_v01 v4 = QCMAP_WWAN_STATUS_PLACEHOLDER;
		qcmap_msgr_wwan_status_enum_v01 v6 = QCMAP_WWAN_STATUS_PLACEHOLDER;
		rc = c.GetWWANStatus(&v4, &v6, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"v4\":%u,\"v6\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err, v4, v6);
	} else if (!strcmp(cmd, "get-ipv4-state")) {
		uint8_t s = 0;
		rc = c.GetIPv4State(&s, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"state\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err, s);
	} else if (!strcmp(cmd, "get-webserver-wwan")) {
		uint8_t a = 0;
		rc = c.GetWebserverWWANAccess(&a, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"allowed\":%u}\n",
		       rc != 0 ? "true" : "false", rc, err, a);
	} else if (!strcmp(cmd, "get-wwan-policy-hex")) {
		// Raw dump of the 120-byte qcmap_msgr_net_policy_info_v01 struct.
		// Used once to RE field offsets; keep in-tree because future
		// firmware updates may shift the layout.
		qcmap_msgr_net_policy_info_v01 pol = {};
		rc = c.GetWWANPolicy(&pol, &err);
		printf("{\"ok\":%s,\"rc\":%d,\"err\":%u,\"hex\":\"",
		       rc != 0 ? "true" : "false", rc, err);
		for (int i = 0; i < 120; i++) printf("%02x", pol._raw[i]);
		printf("\"}\n");
	} else {
		fprintf(stderr, "unknown command: %s\n", cmd);
		return 2;
	}
	// Skip the C++ destructor: the RE'd ~QCMAP_Client() segfaults on this
	// firmware -- probably because our reconstructed layout misses an
	// internal field it tries to free. _exit() bypasses atexit handlers
	// and static destructors entirely, which is what we want for a
	// short-lived helper binary.
	fflush(stdout); fflush(stderr);
	// Success is rc != 0 (QCMAP_Client methods return 1 on success,
	// 0 on QMI failure, with the error code written to *err).
	_exit(rc != 0 ? 0 : 1);
}
