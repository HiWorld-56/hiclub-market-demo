#!/usr/bin/env python3
"""Capture a bounded sequence of actual test-phone display frames on Mac mini."""
import os,subprocess,time
from pathlib import Path
root=Path.home()/".config/hi/market-commerce-dev/robot-entry-20261113/phone"
phase=os.environ.get("PHONE_RECORD_PHASE", "")
if phase:
 if not phase.isascii() or not phase.replace("-", "").isalnum():raise ValueError("Invalid phase")
 root=root/phase
root.mkdir(parents=True,exist_ok=True,mode=0o700)
adb=Path.home()/"Documents/DevTools/Android/sdk/platform-tools/adb"
stop=root/"stop.req"
if stop.exists():stop.unlink()
started=time.monotonic()
with (root/"frames.tsv").open("w") as index:
 for i in range(600):
  if time.monotonic()-started>150 or stop.exists():break
  begin=time.monotonic()
  r=subprocess.run([str(adb),"-s","OBHYY9INQGW4CEGE","exec-out","screencap","-p"],check=True,capture_output=True,timeout=8)
  if not r.stdout.startswith(b"\x89PNG\r\n\x1a\n"):raise ValueError("Invalid native screenshot")
  f=root/f"phone-{i:04d}.png";f.write_bytes(r.stdout)
  index.write(f"{begin-started:.6f}\t{f.name}\n");index.flush()
  time.sleep(max(0,.25-(time.monotonic()-begin)))
print("actual frames captured",i+1,flush=True)
