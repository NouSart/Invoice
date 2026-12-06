import socket
import subprocess
import sys
import threading
import time
import urllib.request
from pathlib import Path

import uvicorn

from app.config import DATA_DIR, ensure_dirs
from app.main import app


def _setup_stdio_for_noconsole() -> None:
    """PyInstaller --noconsole sets sys.stdout/stderr to None, which breaks uvicorn logging."""
    ensure_dirs()
    log_path = DATA_DIR / "app.log"
    if sys.stdout is None:
        sys.stdout = open(log_path, "a", encoding="utf-8", buffering=1)
    if sys.stderr is None:
        sys.stderr = open(log_path, "a", encoding="utf-8", buffering=1)


def _find_free_port(preferred: int = 8000) -> int:
    for port in (preferred, *range(8001, 8050)):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            if s.connect_ex(("127.0.0.1", port)) != 0:
                return port
    return preferred


def _wait_health(url: str, timeout: float = 15.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=1.0) as resp:
                if resp.status == 200:
                    return True
        except Exception:
            time.sleep(0.2)
    return False


def _find_edge() -> str | None:
    candidates = [
        Path(r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe"),
        Path(r"C:\Program Files\Microsoft\Edge\Application\msedge.exe"),
    ]
    for p in candidates:
        if p.is_file():
            return str(p)
    return None


def _show_tray_fallback(url: str) -> None:
    """Keep server alive with a minimal native control window when Edge hands off to an existing process."""
    import tkinter as tk
    import webbrowser

    root = tk.Tk()
    root.title("团队发票报销工作台")
    root.geometry("320x130")
    root.resizable(False, False)

    tk.Label(root, text=f"服务运行中：{url}", pady=12).pack()
    btn_frame = tk.Frame(root)
    btn_frame.pack(pady=6)
    tk.Button(btn_frame, text="打开工作台", width=12, command=lambda: webbrowser.open(url)).pack(
        side=tk.LEFT, padx=6
    )
    tk.Button(btn_frame, text="退出服务", width=12, command=root.destroy).pack(
        side=tk.LEFT, padx=6
    )
    root.mainloop()


def main() -> None:
    _setup_stdio_for_noconsole()
    port = _find_free_port(8000)
    url = f"http://127.0.0.1:{port}"

    config = uvicorn.Config(app, host="127.0.0.1", port=port, log_config=None)
    server = uvicorn.Server(config)

    t = threading.Thread(target=server.run, daemon=True)
    t.start()

    if not _wait_health(f"{url}/api/health"):
        print(f"Server failed to start at {url}", file=sys.stderr)
        return

    edge = _find_edge()
    if edge:
        t0 = time.time()
        proc = subprocess.Popen(
            [
                edge,
                f"--app={url}",
                "--window-size=1280,860",
                "--no-first-run",
                f"--user-data-dir={DATA_DIR / 'edge_app_profile'}",
            ]
        )
        proc.wait()
        # If Edge handed off to an existing Edge process and exited immediately, keep server alive via minimal control window
        if time.time() - t0 < 3.0:
            _show_tray_fallback(url)
        server.should_exit = True
    else:
        _show_tray_fallback(url)
        server.should_exit = True


if __name__ == "__main__":
    main()
