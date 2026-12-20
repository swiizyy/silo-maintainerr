#!/bin/sh
set -eu
os=${1:-$(go env GOOS)}
arch=${2:-$(go env GOARCH)}
mkdir -p dist
go build -o silo-maintainerr .
./silo-maintainerr manifest > dist/manifest.json
CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o dist/plugin .
cd dist
python3 - "$os" "$arch" <<'PY'
import sys,json,hashlib,zipfile
os,arch=sys.argv[1:]
m=json.load(open('manifest.json'))
m['supportedPlatforms']=[dict(os=os,arch=arch)]
m['checksum']=hashlib.sha256(open('plugin','rb').read()).hexdigest()
with zipfile.ZipFile(f'maintainerr-{os}-{arch}.zip','w',zipfile.ZIP_DEFLATED) as z:
 z.writestr('manifest.json',json.dumps(m))
 z.write('plugin')
PY
