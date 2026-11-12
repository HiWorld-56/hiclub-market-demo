#!/usr/bin/env bash
set -euo pipefail
root="$HOME/deploy/product-market-demo"
test -r "$root/data/demo.db"
mkdir -p "$root/backups"
chmod 700 "$root/backups"
python3 - "$root" <<'PY'
from pathlib import Path
import sqlite3,sys,datetime,os
root=Path(sys.argv[1]);name=datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%d-%H%M%S")
dest=root/"backups"/("demo-"+name+".db")
src=sqlite3.connect("file:"+str(root/"data/demo.db")+"?mode=ro",uri=True)
out=sqlite3.connect(dest);src.backup(out);out.close();src.close();os.chmod(dest,0o600)
print(dest.name)
PY
