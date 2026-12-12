"""Exercise installed Session Map, OMP, Herdr and Rex with throwaway stores only.

Usage: python3 tests/terminal-handoff.py /abs/session-map /abs/omp /abs/herdr /abs/rex
No prompt is submitted. No host environment, vault, desktop socket or model key
is forwarded. Linux only. A same-host transfer is not a physical machine move.
"""

import base64
import contextlib
import hashlib
import json
import os
import shlex
import signal
import subprocess as sp
import sys
import tempfile
import time
import uuid
from pathlib import Path

sm, omp, herdr, rex = (str(Path(p).resolve(strict=True)) for p in sys.argv[1:])
with (
    tempfile.TemporaryDirectory(prefix="sm-hop-", dir="/tmp") as tmp,
    contextlib.ExitStack() as cleanup,
):
    root = Path(tmp)
    (root / "herdr").symlink_to(herdr)
    (root / "rex").symlink_to(rex)
    env = {
        "PATH": tmp + ":/usr/bin:/bin",
        "SHELL": "/bin/sh",
        "TERM": "xterm-256color",
        "LANG": "C.UTF-8",
        "SESSION_MAP_OMP": str(root / "omp"),
        "TMPDIR": tmp,
    }
    for key in (
        "HOME",
        "XDG_CONFIG_HOME",
        "XDG_STATE_HOME",
        "XDG_CACHE_HOME",
        "XDG_DATA_HOME",
        "XDG_RUNTIME_DIR",
    ):
        d = root / key
        d.mkdir(mode=0o700)
        env[key] = str(d)
    # Fixed host-approved test executable: no extensions or auxiliary provider lookups.
    # Native transfer commands are verbatim; normal launches start the real OMP UI.
    (root / "omp").write_text(
        '#!/bin/sh\ncase "$1" in session) exec '
        + shlex.quote(omp)
        + ' "$@";; esac\nexec '
        + shlex.quote(omp)
        + ' --offline --no-tools --no-extensions --no-skills --no-rules --no-title --no-context-files "$@"\n'
    )
    (root / "omp").chmod(0o700)

    def run(*args, check=True):
        return sp.run(
            list(map(str, args)),
            cwd=root,
            env=env,
            capture_output=True,
            text=True,
            timeout=20,
            check=check,
        )

    def text(*args):
        r = run(*args, check=False)
        if r.returncode:
            raise RuntimeError(f"{args}: {r.stderr} {r.stdout}")
        return r.stdout.strip()

    def until(probe, label):
        deadline = time.monotonic() + 12
        while time.monotonic() < deadline:
            if probe():
                return
            time.sleep(0.05)
        raise RuntimeError("timed out: " + label)

    def server(sock, *args):
        p = sp.Popen(
            list(map(str, args)),
            env=env,
            cwd=root,
            stdin=sp.DEVNULL,
            stdout=sp.DEVNULL,
            stderr=sp.DEVNULL,
            start_new_session=True,
        )

        def stop():
            if p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=3)
                except sp.TimeoutExpired:
                    os.killpg(p.pid, signal.SIGKILL)
                    p.wait()

        cleanup.callback(stop)
        until(sock.is_socket, "private server socket")
        return stop

    source = root / "source"
    dest = root / "relocated"
    source.mkdir()
    (source / "untracked.note").write_text("still dirty\n")
    old_store = root / "omp-source"
    new_store = root / "omp-destination"
    bucket = old_store / "sessions" / "source"
    bucket.mkdir(parents=True)
    env["PI_CODING_AGENT_DIR"] = str(old_store)
    native_uuid = str(uuid.uuid4())
    stamp = "2026-02-01T00:00:00.000Z"
    marker = "MAP-OLDER-CONVERSATION"
    data = base64.b64decode(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAI+o2y8AAAAASUVORK5CYII="
    )
    digest = hashlib.sha256(data).hexdigest()
    (old_store / "blobs").mkdir()
    (old_store / "blobs" / digest).write_bytes(data)

    def journal(uid, when, label):
        path = bucket / (
            when.replace(":", "-").replace(".", "-") + "_" + uid + ".jsonl"
        )
        rows = [
            {
                "type": "session",
                "version": 3,
                "id": uid,
                "cwd": str(source),
                "timestamp": when,
            },
            {
                "type": "message",
                "id": "b23e8541",
                "parentId": None,
                "timestamp": when,
                "message": {
                    "role": "user",
                    "timestamp": 1,
                    "content": [
                        {"type": "text", "text": label},
                        {
                            "type": "image",
                            "data": "blob:sha256:" + digest,
                            "mimeType": "image/png",
                        },
                    ],
                },
            },
        ]
        path.write_text("".join(json.dumps(r) + "\n" for r in rows))
        return path

    old = journal(native_uuid, stamp, marker)
    journal(str(uuid.uuid4()), "2026-02-02T00:00:00.000Z", "WRONG-NEWER-CONVERSATION")
    text(sm, "init")
    entry = text(sm, "add", "local", "Storage regression")
    text(sm, "thread", "bind", entry, source, old)
    h = [herdr, "--session", "drill"]
    hsock = Path(env["XDG_CONFIG_HOME"]) / "herdr/sessions/drill/herdr.sock"
    hstop = server(hsock, *h, "server")
    pane = json.loads(text(*h, "workspace", "create", "--cwd", source))["result"][
        "root_pane"
    ]["pane_id"]
    text(*h, "pane", "run", pane, shlex.join([sm, "open", entry]))
    try:
        text(
            *h,
            "pane",
            "wait-output",
            pane,
            "--match",
            marker,
            "--source",
            "recent",
            "--timeout",
            "10000",
        )
    except Exception:
        print(text(*h, "pane", "read", pane, "--raw"), file=sys.stderr)
        raise
    duplicate = run(sm, "open", entry, check=False)
    assert duplicate.returncode and "already open" in duplicate.stderr, duplicate.stderr
    text(sm, "presenter", "pin", entry, "herdr", hsock, pane)
    text(sm, "presenter", "focus", entry)
    text(*h, "pane", "close", pane)
    hstop()
    pack = root / "original.tar"
    text(sm, "thread", "pack", old, pack)
    source.rename(dest)
    env["PI_CODING_AGENT_DIR"] = str(new_store)
    new_store.mkdir()
    landed = json.loads(
        text(sm, "thread", "unpack", "--accept-native-merge", native_uuid, pack, dest)
    )
    assert (
        landed["id"] == native_uuid
        and landed["identity"] == "same-id"
        and landed["missing_archive_blobs"] == []
    ), landed
    assert (new_store / "blobs" / digest).read_bytes() == data and (
        dest / "untracked.note"
    ).read_text() == "still dirty\n"
    text(sm, "unbind", entry)
    text(sm, "thread", "bind", entry, dest, landed["path"])
    rsock = root / "rex.sock"
    ep = "unix://" + str(rsock)
    r = [rex, "-S", ep, "--autostart=false"]
    server(
        rsock,
        rex,
        "server",
        "run",
        "--listen",
        ep,
        "--state-dir",
        root / "rex-state",
        "--no-fs",
    )
    session = json.loads(
        text(
            *r, "new", "--cwd", dest, "--shell=none", "--json", "--", sm, "open", entry
        )
    )
    sid = session["session_id"]
    block = session["initial_windows"][0]["block_ids"][0]

    def screen():
        return text(*r, "capture", "-s", sid, "-b", block, "--trim")

    try:
        until(lambda: marker in screen(), "older transcript in Rex")
    except Exception:
        print(screen(), file=sys.stderr)
        raise
    assert "WRONG-NEWER-CONVERSATION" not in screen()
    text(sm, "presenter", "pin", entry, "rex", rsock, sid, block)
    text(sm, "presenter", "focus", entry)
    print(
        "PASS: older transcript in Herdr and Rex; duplicate refused; same UUID, note and attachment survived relocation."
    )
