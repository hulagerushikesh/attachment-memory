import json, html, subprocess, sys, os, base64
S = os.path.dirname(os.path.abspath(__file__))
d = json.load(open(sys.argv[1])); repo = sys.argv[2]; out = sys.argv[3]
img = base64.b64encode(open(os.path.join(repo, "docs/demo/upload-error.png"), "rb").read()).decode()
e = html.escape
css = """body{margin:0;background:#0f1419;font-family:-apple-system,Helvetica,sans-serif;color:#e6e6e6;width:960px;height:540px;overflow:hidden}
.bar{height:34px;background:#1c232b;display:flex;align-items:center;padding:0 14px;gap:8px;font-size:14px;color:#8b98a5}
.dot{width:12px;height:12px;border-radius:6px;display:inline-block}
.wrap{padding:26px 36px}
.tag{font-size:14px;letter-spacing:.08em;color:#8b98a5;text-transform:uppercase;margin-bottom:16px}
.you{background:#1e2a36;border-radius:10px;padding:14px 18px;margin-bottom:16px;font-size:19px;line-height:1.45}
.you b,.ai b{color:#7cc4ff}
.ai{padding:4px 4px;font-size:19px;line-height:1.5}
.saved{color:#7ee2a8;font-size:17px;margin-top:10px}
.cap{position:absolute;bottom:22px;left:0;right:0;text-align:center;font-size:24px;font-weight:700;color:#fff}
.card{background:#151c23;border:1px solid #2c3742;border-radius:10px;padding:16px 20px;font-size:15.5px;line-height:1.5}
.card div{margin:3px 0}.k{color:#8b98a5;display:inline-block;width:78px}
.center{display:flex;flex-direction:column;align-items:center;justify-content:center;height:470px;text-align:center}
"""
def page(body, cap="", title="Claude Code"):
    bar = '<div class="bar"><span class="dot" style="background:#ff5f57"></span><span class="dot" style="background:#febc2e"></span><span class="dot" style="background:#28c840"></span>&nbsp; %s</div>' % e(title)
    c = '<div class="cap">%s</div>' % e(cap) if cap else ""
    return "<html><head><meta charset=utf-8><style>%s</style></head><body>%s<div class=wrap>%s</div>%s</body></html>" % (css, bar, body, c)
f, s, n = d["first"], d["second"], d["note"]
pic = '<img src="data:image/png;base64,%s" style="width:330px;border-radius:6px;display:block;margin-bottom:10px">' % img
frames = [
 (page('<div class=tag>Session 1</div><div class=you><b>You</b><br>%s%s</div>' % (pic, e(f["prompt"])), "1. Paste a screenshot and decide something", "Claude Code — session 1"), 3.2),
 (page('<div class=tag>Session 1</div><div class=you><b>You</b><br>%s%s</div><div class=saved>● Saved note %s</div>' % (pic, e(f["prompt"]), e(n["id"])), "A short note is saved on your computer", "Claude Code — session 1"), 3.0),
 (page('<div class=center><div style="font-size:34px;font-weight:700">Session closed. New session started.</div><div style="font-size:20px;color:#8b98a5;margin-top:14px">The screenshot is not shared again. Real Claude Code run, text unedited.</div></div>', "", "Claude Code — session 2"), 2.4),
 (page('<div class=tag>Session 2 · brand-new session</div><div class=you><b>You</b><br>%s</div>' % e(s["prompt"]), "2. Ask about it in a new session", "Claude Code — session 2"), 2.2),
 (page('<div class=tag>Session 2 · brand-new session</div><div class=you><b>You</b><br>%s</div><div class=ai><b>Claude</b><br>%s</div>' % (e(s["prompt"]), e(s["answer"])), "It still knows the exact error and the decision", "Claude Code — session 2"), 6.5),
 (page('<div class=tag>The note it used</div><div class=card><div><span class=k>%s</span>%s</div><div><span class=k>showed</span>%s</div><div><span class=k>details</span>%s</div><div><span class=k>why</span>%s</div><div><span class=k>outcome</span>%s</div></div>' % (e(n["id"]), e(n["title"]), e(n["showed"]), e(n["details"]), e(n["why"]), e(n["outcome"])), "Notes, not files. Stored locally. No tracking.", "Attachment Memory"), 6.0),
 (page('<div class=center><div style="font-size:44px;font-weight:800">Attachment Memory</div><div style="font-size:21px;color:#b8c2cc;margin-top:14px">For Claude Code and Codex · free and open source</div><div style="font-size:19px;color:#7cc4ff;margin-top:22px">github.com/hulagerushikesh/attachment-memory</div></div>', "", "Attachment Memory"), 3.5),
]
chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
lst = []
for i, (h, dur) in enumerate(frames):
    p = os.path.join(S, "f%d.html" % i); open(p, "w").write(h)
    png = os.path.join(S, "f%d.png" % i)
    subprocess.run([chrome, "--headless", "--disable-gpu", "--user-data-dir=" + os.path.join(S, "chr"), "--hide-scrollbars", "--window-size=960,540", "--screenshot=" + png, "file://" + p], check=True, capture_output=True)
    lst.append("file '%s'\nduration %s" % (png, dur))
lst.append("file '%s'" % os.path.join(S, "f%d.png" % (len(frames) - 1)))
open(os.path.join(S, "list.txt"), "w").write("\n".join(lst) + "\n")
subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-f", "concat", "-safe", "0", "-i", os.path.join(S, "list.txt"),
  "-vf", "fps=10,split[a][b];[a]palettegen=max_colors=128[p];[b][p]paletteuse=dither=none", "-loop", "0", out], check=True)
print("ok", os.path.getsize(out))
