"""Tests for the check-first recorder. Run: python3 -m unittest discover tests"""

import base64
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
PROBE = os.path.join(ROOT, "probe", "probe.py")
PICTURE = b"\x89PNG\r\n\x1a\n" + b"fake picture bytes" * 20


def user_line(with_picture=True, text="hello"):
    content = []
    if with_picture:
        content.append(
            {
                "type": "image",
                "source": {
                    "type": "base64",
                    "media_type": "image/png",
                    "data": base64.b64encode(PICTURE).decode(),
                },
            }
        )
    content.append({"type": "text", "text": text})
    line = {
        "type": "user",
        "timestamp": "2026-11-28T10:00:00Z",
        "entrypoint": "claude-desktop",
        "message": {"role": "user", "content": content},
    }
    if with_picture:
        line["imagePasteIds"] = [1]
    return json.dumps(line) + "\n"


def tool_screenshot_line():
    inner = {
        "type": "image",
        "source": {"type": "base64", "media_type": "image/jpeg", "data": "QUJD"},
    }
    line = {
        "type": "user",
        "message": {
            "role": "user",
            "content": [{"type": "tool_result", "tool_use_id": "t1", "content": [inner]}],
        },
    }
    return json.dumps(line) + "\n"


class ProbeTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = os.path.join(self.tmp.name, "home")
        self.transcript = os.path.join(self.tmp.name, "session.jsonl")
        open(self.transcript, "w").close()

    def tearDown(self):
        self.tmp.cleanup()

    def fire(self, event, cwd=ROOT, raw=None, **extra):
        payload = {
            "hook_event_name": event,
            "session_id": "s1",
            "cwd": cwd,
            "transcript_path": self.transcript,
        }
        payload.update(extra)
        done = subprocess.run(
            [sys.executable, PROBE],
            input=raw if raw is not None else json.dumps(payload),
            capture_output=True,
            text=True,
            env=dict(os.environ, AM_HOME=self.home),
        )
        return done

    def log(self):
        with open(os.path.join(self.home, "probe-log.jsonl")) as handle:
            return [json.loads(line) for line in handle]

    def test_pasted_picture_is_found_with_real_fingerprint(self):
        with open(self.transcript, "a") as handle:
            handle.write(user_line())
        self.fire("Stop")
        found = self.log()[-1]["transcript"]["new_pasted"]
        self.assertEqual(len(found), 1)
        self.assertEqual(found[0]["sha256"], hashlib.sha256(PICTURE).hexdigest())
        self.assertEqual(found[0]["bytes"], len(PICTURE))
        self.assertEqual(found[0]["media_type"], "image/png")

    def test_only_new_part_of_record_is_read(self):
        with open(self.transcript, "a") as handle:
            handle.write(user_line())
        self.fire("Stop")
        self.fire("Stop")
        second = self.log()[-1]["transcript"]
        self.assertEqual(second["new_pasted"], [])
        self.assertEqual(second["total_pasted"], 1)
        with open(self.transcript, "a") as handle:
            handle.write(user_line())
        self.fire("Stop")
        third = self.log()[-1]["transcript"]
        self.assertEqual(len(third["new_pasted"]), 1)
        self.assertEqual(third["total_pasted"], 2)

    def test_half_written_line_is_left_for_next_time(self):
        full = user_line()
        with open(self.transcript, "a") as handle:
            handle.write(full[:50])
        self.fire("Stop")
        self.assertEqual(self.log()[-1]["transcript"]["total_pasted"], 0)
        with open(self.transcript, "a") as handle:
            handle.write(full[50:])
        self.fire("Stop")
        self.assertEqual(self.log()[-1]["transcript"]["total_pasted"], 1)

    def test_assistant_screenshots_are_not_counted_as_pasted(self):
        with open(self.transcript, "a") as handle:
            handle.write(tool_screenshot_line())
        self.fire("Stop")
        seen = self.log()[-1]["transcript"]
        self.assertEqual(seen["new_pasted"], [])
        self.assertEqual(seen["total_tool_images"], 1)

    def test_hold_happens_once_and_only_when_asked(self):
        quiet = self.fire("Stop")
        self.assertEqual(quiet.stdout, "")
        self.fire("UserPromptSubmit", prompt="Probe test - what is this?")
        held = self.fire("Stop", stop_hook_active=False)
        self.assertEqual(json.loads(held.stdout)["decision"], "block")
        again = self.fire("Stop", stop_hook_active=True)
        self.assertEqual(again.stdout, "")

    def test_never_holds_when_already_held(self):
        self.fire("UserPromptSubmit", prompt="probe test")
        result = self.fire("Stop", stop_hook_active=True)
        self.assertEqual(result.stdout, "")

    def test_session_start_marker_names_the_source(self):
        result = self.fire("SessionStart", source="compact")
        self.assertIn("harbour", result.stdout)
        self.assertIn("compact", result.stdout)

    def test_other_projects_get_no_output_and_no_text_recorded(self):
        elsewhere = self.tmp.name
        start = self.fire("SessionStart", cwd=elsewhere, source="startup")
        self.assertEqual(start.stdout, "")
        self.fire("UserPromptSubmit", cwd=elsewhere, prompt="probe test secret words")
        stop = self.fire("Stop", cwd=elsewhere)
        self.assertEqual(stop.stdout, "")
        with open(os.path.join(self.home, "probe-log.jsonl")) as handle:
            self.assertNotIn("secret words", handle.read())

    def test_bad_input_never_fails(self):
        for raw in ("", "not json", "[1, 2]"):
            result = self.fire("Stop", raw=raw)
            self.assertEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")

    def test_missing_record_never_fails(self):
        result = self.fire("Stop", transcript_path="/nonexistent/file.jsonl")
        self.assertEqual(result.returncode, 0)
        self.assertFalse(self.log()[-1]["transcript"]["exists"])


if __name__ == "__main__":
    unittest.main()
