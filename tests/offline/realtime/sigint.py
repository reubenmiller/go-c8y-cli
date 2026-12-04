"""Runs a command, sends it SIGINT (Ctrl-C) after a delay and prints its stdout and
stderr, then "exit=<code>" with the exit code as a shell reports it (128 + the
signal for a command which the signal ended, e.g. 130 for SIGINT).

usage: sigint.py <delay seconds> <command> [args...]
"""
import signal
import subprocess
import sys
import time

delay = float(sys.argv[1])
proc = subprocess.Popen(sys.argv[2:], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
time.sleep(delay)
proc.send_signal(signal.SIGINT)
try:
    out, _ = proc.communicate(timeout=60)
except subprocess.TimeoutExpired:
    proc.kill()
    out, _ = proc.communicate()
code = proc.returncode
sys.stdout.write(out.decode())
print("exit=%d" % (128 - code if code < 0 else code))
