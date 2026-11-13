#!/usr/bin/env python3
"""Host-only SQLite backups; config/masterKey stays inside private backup directory."""
import argparse,datetime,json,os,shutil,sqlite3
from pathlib import Path
p=argparse.ArgumentParser()
p.add_argument("data");p.add_argument("config");p.add_argument("destination")
a=p.parse_args();data=Path(a.data);cfg=Path(a.config);destination=Path(a.destination)
assert (data/"portal.db").is_file() and cfg.is_file()
os.umask(0o077);destination.mkdir(parents=True,exist_ok=True);destination.chmod(0o700)
stamp=datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%d-%H%M%S")
temporary=destination/(".tmp-"+stamp);temporary.mkdir(mode=0o700)
files=[data/"portal.db",*sorted(data.glob("merchants/*/business.db"))];manifest=[]
try:
 shutil.copyfile(cfg,temporary/"config.json");(temporary/"config.json").chmod(0o600)
 for source in files:
  relative=source.relative_to(data);target=temporary/"data"/relative;target.parent.mkdir(parents=True,mode=0o700,exist_ok=True)
  with sqlite3.connect(source) as src,sqlite3.connect(target) as dst:
   src.backup(dst)
   if dst.execute("PRAGMA integrity_check").fetchone()[0]!="ok":raise RuntimeError("backup integrity failure")
  target.chmod(0o600);manifest.append(str(relative))
 (temporary/"manifest.json").write_text(json.dumps({"createdAt":stamp,"databases":manifest,"consistentPerDatabase":True},indent=2))
 final=destination/stamp;temporary.rename(final)
 print(json.dumps({"backup":str(final),"databases":len(files),"integrity":"ok"}))
except Exception:
 shutil.rmtree(temporary);raise
