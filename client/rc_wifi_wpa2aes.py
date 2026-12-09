"""Idempotently set both SSIDs to WPA2-AES (securitymode=3). Matches the
browser UI's exact payload shape (form field names + renamed duplicates).
"""
import json, pathlib, sys, time
sys.path.insert(0, "/tmp")
from rc_api import RC400, _password_decode, _password_encode

TARGET = 3  # g_SSIDSecurityWpa2 = WPA2-AES only


def build_entry(cur, pri, ts, t0, target_mode):
    """Rebuild one wifiList entry in the exact shape the browser sends."""
    plaintext = _password_decode(cur["securitykey"], pri)
    enc = _password_encode(plaintext, pri, ts, t0)
    # order matches the browser's serializeArray() + extra assignments
    return {
        "freqband": cur["freqband"],
        "status": str(cur["ssidstatus"]),   # form uses "status", keeps as string
        "ssid": cur["ssid"],
        "securitymode": target_mode,
        "securitykey": enc,
        "mode": cur["mode"],
        "channel": cur["channel"],
        "bandwidth": cur["bandwidth"],
        "broadcast": cur["broadcast"],
        "sleeptime": cur["sleeptime"],
        "wmm": str(cur["wmmenable"]),       # form uses "wmm", keeps as string
        "userprivacy": str(cur["apisolate"]),
        "maxuser": cur["maxuser"],
        "band": cur["band"],
        "wmmenable": cur["wmmenable"],
        "apisolate": cur["apisolate"],
    }


def main():
    r = RC400()
    r.login("admin", pathlib.Path("/tmp/rc-pass").read_text().rstrip("\n"))
    info = r.call("/goform/GetLoginInfo")
    pri, ts = info["priKey"].split("x")
    t0 = int(time.time())
    wifi = r.call("/action/GetWirelessInfo")
    cur = [s["securitymode"] for s in wifi["wifiList"]]
    print(f"current securitymodes: {cur}")
    if all(m == TARGET for m in cur):
        print("no-op: already WPA2-AES on all SSIDs")
        return

    payload = {"wifiList": [build_entry(s, pri, ts, t0, TARGET)
                            for s in wifi["wifiList"]]}
    res = r.call("/action/SetWirelessInfo", payload)
    print(f"response: {res}")
    if res.get("retcode") == 0:
        print("SUCCESS")
    else:
        print(f"FAILED (retcode={res.get('retcode')})")
        sys.exit(1)


if __name__ == "__main__":
    main()
