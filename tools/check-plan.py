"""Compare the actual shipped C planner to Core Reference over its whole finite domain."""

import ctypes as C
from itertools import product
import json
import os
from pathlib import Path
import shlex
import subprocess
import sys

vive, tmp = sys.argv[1:]
root = Path(__file__).resolve().parents[1]
source = root / 'native/plan/lib.vive'
lib = Path(tmp) / 'plan.so'
subprocess.run([*shlex.split(os.environ.get('CC', 'cc')), '-O2', '-shared', '-fPIC', '-std=c11',
                '-I', root / 'internal/viveruntime', *sorted((root / 'internal/nativeplan').glob('unit_*.c')),
                '-o', lib], check=True)
library = C.CDLL(str(lib))
for entry, domains in [('decide', [range(4), range(7), (False, True)]), ('observe_bay', [range(4), range(5)])]:
    function = getattr(library, 'vive_sm_plan_' + entry)
    function.argtypes = [C.c_uint64] * len(domains) + [C.POINTER(C.c_uint64)]
    function.restype = C.c_bool
    cases = list(product(*domains))
    requests = ''.join(json.dumps(dict(operation='run', path=str(source), entry=entry,
                                       inputs=row, observationOnly=True)) + '\n' for row in cases)
    replies = subprocess.check_output([vive, 'serve'], input=requests, text=True).splitlines()
    for inputs, line in zip(cases, replies, strict=True):
        result = C.c_uint64()
        ok = function(*inputs, C.byref(result))
        obs = json.loads(line)['result']['observation']
        if not ok or obs['status'] != 'ok' or result.value != obs['value']:
            raise SystemExit(f'{entry}{inputs}: native=(ok={ok}, value={result.value}), Reference={obs}')
    print(f'{len(cases)} native {entry} results matched Core Reference')
