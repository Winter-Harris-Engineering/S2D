"""Capture Speech Dispatcher's actual utterances and synthesize them to WAV."""
import json
import os
from pathlib import Path
import subprocess
import sys
import time

root = Path(os.environ['S2D_A11Y_OUTPUT'])
text = sys.stdin.read()
name = str(time.time_ns()) + '.wav'
with (root / 'speech.jsonl').open('a') as stream:
    stream.write(json.dumps({'time': time.time(), 'text': text, 'audio': name}) + '\n')
subprocess.run([os.environ['S2D_A11Y_ESPEAK'], '-v', 'en-us', '-s', '190', '-w',
                str(root / 'audio' / name), '--stdin'], input=text, text=True, check=True)
