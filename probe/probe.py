#!/usr/bin/env python3
"""Check-first recorder for Attachment Memory (proof step 1).

Claude Code runs this at set moments (session start, prompt submitted, end of
reply, before and after shortening, session end). It writes down what Claude
Code hands over, and looks in the session record for pasted pictures and
documents. It never stores picture data: only a fingerprint, type and size.

It answers three questions the design rests on:
  1. Is a pasted picture in the session record by the end of the reply?
  2. Can the end-of-reply check send the assistant back to do one more thing?
  3. Does text printed at session start arrive again after shortening?

Outside this project's folder it records field names and sizes only, never
the text. It always exits 0, so it cannot break a session.
"""

import base64
import hashlib
import json
import os
import sys
import time

PROJECT_DIR = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
HOME_DIR = os.environ.get("AM_HOME") or os.path.expanduser("~/.attachment-memory")
LOG_PATH = os.path.join(HOME_DIR, "probe-log.jsonl")
STATE_DIR = os.path.join(HOME_DIR, "probe-state")

HOLD_PHRASE = "probe test"
HOLD_REASON = (
    "Attachment Memory check: before you finish, add one final line that says "
    "exactly: probe hold received"
)
MARKER_WORDS = {
    "startup": "walnut",
    "resume": "lantern",
    "clear": "meadow",
    "compact": "harbour",
    "fork": "pebble",
}
PREVIEW_CHARS = 120
ATTACHMENT_TYPES = ("image", "document")


def describe(value, with_preview):
    """Summarise one field: its type and size, plus a short preview if allowed."""
    if isinstance(value, str):
        out = {"type": "str", "len": len(value)}
        if with_preview:
            out["preview"] = value[:PREVIEW_CHARS]
        return out
    if isinstance(value, bool):
        return {"type": "bool", "value": value}
    if isinstance(value, (int, float)):
        return {"type": "number", "value": value}
    if value is None:
        return {"type": "null"}
    if isinstance(value, list):
        return {"type": "list", "len": len(value)}
    if isinstance(value, dict):
        return {"type": "dict", "keys": sorted(value.keys())[:30]}
    return {"type": type(value).__name__}


def fingerprint(b64_data):
    """SHA-256 of the real bytes, so the same picture always gets the same id."""
    try:
        raw = base64.b64decode(b64_data, validate=False)
    except Exception:
        raw = b64_data.encode("utf-8", "replace")
    return hashlib.sha256(raw).hexdigest(), len(raw)


def blocks_from_line(obj):
    """Yield (where, block) for each picture or document in one record line."""
    message = obj.get("message") or {}
    content = message.get("content")
    if not isinstance(content, list):
        return
    for block in content:
        if not isinstance(block, dict):
            continue
        kind = block.get("type")
        if kind in ATTACHMENT_TYPES:
            yield "pasted", block
        elif kind == "tool_result" and isinstance(block.get("content"), list):
            for inner in block["content"]:
                if isinstance(inner, dict) and inner.get("type") in ATTACHMENT_TYPES:
                    yield "tool", inner


def scan_transcript(path, session_id):
    """Read only the part of the session record added since the last look."""
    result = {"exists": False}
    if not path or not os.path.isfile(path):
        return result
    started = time.time()
    state_path = os.path.join(STATE_DIR, "%s.json" % (session_id or "unknown"))
    state = {"offset": 0, "pasted": 0, "tool": 0}
    try:
        with open(state_path) as handle:
            state.update(json.load(handle))
    except Exception:
        pass

    size = os.path.getsize(path)
    if state["offset"] > size:  # the record was rewritten; start again
        state = {"offset": 0, "pasted": 0, "tool": 0}

    found = []
    with open(path, "rb") as handle:
        handle.seek(state["offset"])
        for raw_line in handle:  # one line at a time, so a huge record is safe
            if not raw_line.endswith(b"\n"):
                break  # half-written line: leave it for next time
            state["offset"] += len(raw_line)
            if b'"image"' not in raw_line and b'"document"' not in raw_line:
                continue
            try:
                obj = json.loads(raw_line)
            except Exception:
                continue
            if obj.get("type") != "user":
                continue
            for where, block in blocks_from_line(obj):
                source = block.get("source") or {}
                data = source.get("data") or ""
                digest, nbytes = fingerprint(data) if data else ("", 0)
                state[where] += 1
                if where == "pasted":
                    found.append(
                        {
                            "kind": block.get("type"),
                            "media_type": source.get("media_type"),
                            "source_type": source.get("type"),
                            "bytes": nbytes,
                            "sha256": digest,
                            "message_time": obj.get("timestamp"),
                            "paste_ids": obj.get("imagePasteIds"),
                            "entrypoint": obj.get("entrypoint"),
                        }
                    )

    os.makedirs(STATE_DIR, exist_ok=True)
    with open(state_path, "w") as handle:
        json.dump(state, handle)

    result.update(
        {
            "exists": True,
            "size_bytes": size,
            "new_pasted": found,
            "total_pasted": state["pasted"],
            "total_tool_images": state["tool"],
            "scan_ms": round((time.time() - started) * 1000, 1),
        }
    )
    return result


def temp_images(scratchpad_dir):
    """Look at the temporary pictures folder that sits beside the scratchpad."""
    if not scratchpad_dir:
        return None
    folder = os.path.join(os.path.dirname(scratchpad_dir.rstrip("/")), "images")
    if not os.path.isdir(folder):
        return {"folder_exists": False}
    files = []
    for name in sorted(os.listdir(folder))[:50]:
        full = os.path.join(folder, name)
        try:
            with open(full, "rb") as handle:
                raw = handle.read()
            files.append(
                {"name": name, "bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest()}
            )
        except Exception:
            files.append({"name": name, "unreadable": True})
    return {"folder_exists": True, "files": files}


def hold_flag_path(session_id):
    return os.path.join(STATE_DIR, "%s.hold" % (session_id or "unknown"))


def run(raw_input):
    """Handle one event. Returns the text to print (may be empty)."""
    started = time.time()
    try:
        data = json.loads(raw_input) if raw_input.strip() else {}
    except Exception:
        data = {"_unparsed_input_len": len(raw_input)}
    if not isinstance(data, dict):
        data = {"_unexpected_input_type": type(data).__name__}

    event = data.get("hook_event_name")
    session_id = data.get("session_id")
    cwd = data.get("cwd") or ""
    in_project = os.path.realpath(cwd).startswith(PROJECT_DIR) if cwd else False

    record = {
        "time": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "event": event,
        "session_id": session_id,
        "in_project": in_project,
        "fields": {key: describe(value, in_project) for key, value in data.items()},
        "transcript": scan_transcript(data.get("transcript_path"), session_id),
    }
    if in_project:
        record["cwd"] = cwd
        record["temp_images"] = temp_images(data.get("scratchpad_dir"))

    output = ""
    if in_project:
        if event == "SessionStart":
            source = data.get("source") or "unknown"
            word = MARKER_WORDS.get(source, "unknown")
            output = (
                "Attachment Memory check marker. Session start source: %s. "
                "The code word is %s." % (source, word)
            )
            record["action"] = "printed marker (%s)" % word
        elif event == "UserPromptSubmit":
            if HOLD_PHRASE in (data.get("prompt") or "").lower():
                os.makedirs(STATE_DIR, exist_ok=True)
                with open(hold_flag_path(session_id), "w") as handle:
                    handle.write("1")
                record["action"] = "hold requested"
        elif event == "Stop":
            flag = hold_flag_path(session_id)
            if os.path.exists(flag) and not data.get("stop_hook_active"):
                os.remove(flag)
                output = json.dumps({"decision": "block", "reason": HOLD_REASON})
                record["action"] = "held the reply once"

    record["probe_ms"] = round((time.time() - started) * 1000, 1)
    os.makedirs(HOME_DIR, exist_ok=True)
    with open(LOG_PATH, "a") as handle:
        handle.write(json.dumps(record) + "\n")
    return output


def main():
    try:
        output = run(sys.stdin.read())
        if output:
            sys.stdout.write(output)
    except Exception as error:  # never break a session
        try:
            os.makedirs(HOME_DIR, exist_ok=True)
            with open(os.path.join(HOME_DIR, "probe-errors.log"), "a") as handle:
                handle.write("%s %r\n" % (time.strftime("%Y-%m-%dT%H:%M:%S"), error))
        except Exception:
            pass
    sys.exit(0)


if __name__ == "__main__":
    main()
