FROM mcr.microsoft.com/playwright/python:v1.63.0-noble
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*
RUN python -m pip install --no-cache-dir playwright==1.63.0
RUN python -c "from pathlib import Path; import playwright; p=Path('/usr/local/bin/node'); p.exists() or p.symlink_to(Path(playwright.__file__).parent/'driver/node')"
ENV PYTHONDONTWRITEBYTECODE=1 MIDDEN_HOME=/tmp/midden-state MIDDEN_CLAUDE_ROOT=/tmp/no-source/claude MIDDEN_COPILOT_ROOT=/tmp/no-source/copilot MIDDEN_CODEX_ROOT=/tmp/no-source/codex MIDDEN_OPENCODE_DB=/tmp/no-source/opencode.db
WORKDIR /source
