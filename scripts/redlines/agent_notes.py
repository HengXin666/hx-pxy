#!/usr/bin/env -S uv run
"""Project Agent Notes redline entry; implementation lives in the vendored skill."""
import os
import subprocess
import sys
from pathlib import Path

# 项目入口只委托 vendored skill 的 v2 红线
# .agents/notes/implemented/process/2026-12-19-agent-notes-v2.md
repo = Path(subprocess.check_output(['git', '-C', str(Path(__file__).parent), 'rev-parse', '--show-toplevel'], text=True).strip())
gate = repo / '.agents/skills/hx-agent-notes/scripts/redline'
os.execvp('uv', ['uv', 'run', '--with-requirements', str(gate / 'requirements.txt'), 'python', str(gate / 'verify.py'), '--repo', str(repo), *sys.argv[1:]])
