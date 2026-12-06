from pathlib import Path
import os
import sys

if getattr(sys, "frozen", False):
    BUNDLE_DIR = Path(getattr(sys, "_MEIPASS", Path(sys.executable).resolve().parent))
    BASE_DIR = Path(sys.executable).resolve().parent
else:
    BUNDLE_DIR = Path(__file__).resolve().parent.parent
    BASE_DIR = BUNDLE_DIR

DATA_DIR = Path(os.environ.get("INVOICE_DATA_DIR", BASE_DIR / "data"))
DB_PATH = DATA_DIR / "app.db"
FILES_DIR = DATA_DIR / "files"
EXPORTS_DIR = DATA_DIR / "exports"
WEB_DIR = BUNDLE_DIR / "web"

SECRET_KEY = os.environ.get("INVOICE_SECRET_KEY", "local-dev-secret-change-me")
COOKIE_NAME = "invoice_session"
MAX_UPLOAD_BYTES = 50 * 1024 * 1024  # 50 MB


def ensure_dirs() -> None:
    DATA_DIR.mkdir(parents=True, exist_ok=True)
    FILES_DIR.mkdir(parents=True, exist_ok=True)
    EXPORTS_DIR.mkdir(parents=True, exist_ok=True)
