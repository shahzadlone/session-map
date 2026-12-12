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
subprocess.run([args.vive, 'build-lib', source, '--entries', 'decide', 'observe_bay',
                '-o', lib], check=True)
library = C.CDLL(str(lib / 'libvive.so'))


class Result(C.Structure):
    _fields_ = [('ok', C.c_bool), ('out_v0', C.c_uint64)]


def evaluate(entry, *domains):
    function = getattr(library, 'vive_' + entry)
    function.argtypes = [C.c_uint64] * len(domains)
    function.restype = Result
    cases = list(product(*domains))
    requests = ''.join(json.dumps(dict(operation='run', path=str(source), entry=entry,
                                       inputs=row, observationOnly=True)) + '\n' for row in cases)
    replies = subprocess.check_output([args.vive, 'serve'], input=requests, text=True).splitlines()
    values = {}
    for inputs, line in zip(cases, replies, strict=True):
        native = function(*inputs)
        obs = json.loads(line)['result']['observation']
        if not native.ok or obs['status'] != 'ok' or native.out_v0 != obs['value']:
            raise SystemExit(f'{entry}{inputs}: native=(ok={native.ok}, value={native.out_v0}), Reference={obs}')
        values[inputs] = native.out_v0
    print(f'{len(cases)} native {entry} results matched Core Reference')
    return values


kinds, states = range(4), range(7)
actions = evaluate('decide', kinds, states, (False, True))
rows = []
for k in kinds:
    pairs = [f'{{{actions[k, s, False]}, {actions[k, s, True]}}}' for s in states]
    rows.append('\t{' + ', '.join(pairs) + '},')
runtimes, decisions = range(4), range(5)
observations = evaluate('observe_bay', runtimes, decisions)
bay_rows = ['\t{' + ', '.join(str(observations[r, d]) for d in decisions) + '},' for r in runtimes]
text = f'''// Code generated from {source} with Vive {args.revision}; DO NOT EDIT.
// Source SHA-256: {hashlib.sha256(source.read_bytes()).hexdigest()}

package viveplan

// Index order: kind, observed state, machine approval (false/true).
var decisions = [...][{len(states)}][2]uint8{{
''' + '\n'.join(rows) + f'''
}}

// Index order: Bay runtime observation, Bay opening decision.
var observations = [...][{len(decisions)}]uint8{{
''' + '\n'.join(bay_rows) + '\n}\n'
output = Path('table_gen.go')
if args.check:
    if text != output.read_text():
        raise SystemExit(f'{output} is stale; run go generate ./internal/viveplan')
else:
    output.write_text(text)
