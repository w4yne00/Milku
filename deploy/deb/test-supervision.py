"""Run as milku, in a disposable offline container with a migrated test database."""
import os
import signal
import subprocess
import time
from pathlib import Path

assert Path("/.dockerenv").exists() and os.getuid() != 0
assert os.listdir("/sys/class/net") == ["lo"]
with subprocess.Popen(["/opt/milku/run"], env={"PATH": "/usr/bin:/bin"}) as service:
    try:
        children = Path(f"/proc/{service.pid}/task/{service.pid}/children")
        for _ in range(3000):
            assert service.poll() is None, "startup failed before fault injection"
            try:
                args = {int(pid): Path(f"/proc/{pid}/cmdline").read_bytes()
                        for pid in children.read_text().split()}
            except FileNotFoundError:
                continue
            if any(cmd.startswith(b"./WeKnora\0") for cmd in args.values()):
                assert not any(b"nginx" in cmd for cmd in args.values()), "missed startup window"
                reader = next(pid for pid, cmd in args.items() if b"docreader.main" in cmd)
                os.kill(reader, signal.SIGKILL)
                break
            time.sleep(0.02)
        else:
            raise AssertionError("backend did not start")
        assert service.wait(timeout=35) == 1, "supervisor must report a dependency failure"
    finally:
        if service.poll() is None:
            service.terminate()
print("PASS: DocReader exit during startup stopped the service")
