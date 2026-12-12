"""Exhaust the finite Vive input domain once in native C and once in Core Reference."""

import argparse
import ctypes as C
import hashlib
from itertools import product
import json
from pathlib import Path
import subprocess

parser = argparse.ArgumentParser()
parser.add_argument('vive')
parser.add_argument('tmp', type=Path)
parser.add_argument('revision')
parser.add_argument('--check', action='store_true', help='fail instead of replacing a stale table')
args = parser.parse_args()
source = Path('planner.vive')
lib = args.tmp / 'lib'
subprocess.run([args.vive, 'check', source], check=True)
subprocess.run([args.vive, 'build-lib', source, '--entry', 'decide', '--export-name',
                'vive_decide', '-o', lib], check=True)


class Result(C.Structure):
    _fields_ = [('ok', C.c_bool), ('out_v0', C.c_uint64)]


decide = C.CDLL(str(lib / 'libvive.so')).vive_decide
decide.argtypes = [C.c_uint64] * 3
decide.restype = Result
kinds, states = range(4), range(7)
cases = list(product(kinds, states, (False, True)))
requests = ''.join(json.dumps(dict(operation='run', path=str(source), entry='decide',
                                   inputs=row, observationOnly=True)) + '\n' for row in cases)
reference = subprocess.check_output([args.vive, 'serve'], input=requests, text=True).splitlines()
values = {}
for inputs, line in zip(cases, reference, strict=True):
    native = decide(*inputs)
    obs = json.loads(line)['result']['observation']
    if not native.ok or obs['status'] != 'ok' or native.out_v0 != obs['value']:
        raise SystemExit(f'{inputs}: native=(ok={native.ok}, value={native.out_v0}), Reference={obs}')
    values[inputs] = native.out_v0

rows = []
for k in kinds:
    pairs = [f'{{{values[k, s, False]}, {values[k, s, True]}}}' for s in states]
    rows.append('\t{' + ', '.join(pairs) + '},')
text = f'''// Code generated from {source} with Vive {args.revision}; DO NOT EDIT.
// Source SHA-256: {hashlib.sha256(source.read_bytes()).hexdigest()}

package viveplan

// Index order: kind, observed state, machine approval (false/true).
var decisions = [...][{len(states)}][2]uint8{{
''' + '\n'.join(rows) + '\n}\n'
output = Path('table_gen.go')
if args.check:
    if text != output.read_text():
        raise SystemExit(f'{output} is stale; run go generate ./internal/viveplan')
else:
    output.write_text(text)
print(f'{len(cases)} native decisions matched Core Reference')
