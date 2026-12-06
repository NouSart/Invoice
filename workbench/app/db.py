import hashlib
import os
import sqlite3
from contextlib import contextmanager
from datetime import datetime
from typing import Iterator

from .config import DB_PATH, ensure_dirs

# Status constants matching v1.4 + v2.0
INV_UNPROCESSED = 0   # 未处理
INV_PROCESSED = 1     # 已处理 (1发票 + 2购买记录 + 3查验 + 自动生成4pdf)
INV_REIMBURSED = 2    # 已报销 (终态)
INV_REVISION = 3      # 待修订 (撤回 / ac_check 退回)

# Audit action codes (cmt_type)
CMT_CREATE = 0
CMT_UPDATE = 1
CMT_WITHDRAW = 2
CMT_SUBMIT = 3
CMT_CONFIRM = 4
CMT_EXPORT = 5
CMT_PERM_CHANGE = 6
CMT_LOGIN_FAIL = 7
CMT_DELETE = 8
CMT_TOGGLE_USER = 9
CMT_CREATE_USER = 10
CMT_REJECT = 11       # v2.0: ac_check 退回修订

# Target types
TARGET_INVOICE = 0
TARGET_USER = 1
TARGET_EXPORT = 2
TARGET_LOGIN = 3
TARGET_SYSTEM = 4


def now_str() -> str:
    return datetime.now().strftime("%Y%m%d%H%M%S")


def hash_password(password: str, salt: bytes | None = None) -> str:
    if salt is None:
        salt = os.urandom(16)
    dk = hashlib.pbkdf2_hmac("sha256", password.encode("utf-8"), salt, 120_000)
    return f"pbkdf2_sha256${salt.hex()}${dk.hex()}"


def verify_password(password: str, stored: str) -> bool:
    try:
        algo, salt_hex, dk_hex = stored.split("$", 2)
        if algo != "pbkdf2_sha256":
            return False
        dk = hashlib.pbkdf2_hmac(
            "sha256", password.encode("utf-8"), bytes.fromhex(salt_hex), 120_000
        )
        return hashlib.sha256(dk).digest() == hashlib.sha256(bytes.fromhex(dk_hex)).digest()
    except Exception:
        return False


def get_connection() -> sqlite3.Connection:
    ensure_dirs()
    conn = sqlite3.connect(str(DB_PATH), timeout=10.0, check_same_thread=False)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA journal_mode=WAL;")
    conn.execute("PRAGMA foreign_keys=ON;")
    conn.execute("PRAGMA busy_timeout=5000;")
    return conn


@contextmanager
def db_session() -> Iterator[sqlite3.Connection]:
    conn = get_connection()
    try:
        yield conn
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()


SCHEMA_SQL = """
CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    pass_hash     TEXT NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    status        INTEGER NOT NULL DEFAULT 1 CHECK (status IN (0,1)),
    ac_cmt        INTEGER NOT NULL DEFAULT 1 CHECK (ac_cmt IN (0,1)),
    ac_check      INTEGER NOT NULL DEFAULT 0 CHECK (ac_check IN (0,1)),
    ac_export     INTEGER NOT NULL DEFAULT 0 CHECK (ac_export IN (0,1)),
    ac_set        INTEGER NOT NULL DEFAULT 0 CHECK (ac_set IN (0,1)),
    ac_list       INTEGER NOT NULL DEFAULT 1 CHECK (ac_list IN (0,1)),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    last_login_at TEXT
);

CREATE TABLE IF NOT EXISTS invoices (
    id              TEXT PRIMARY KEY,
    owner_id        TEXT NOT NULL REFERENCES users(id),
    invoice_no      TEXT NOT NULL DEFAULT '',
    code            TEXT NOT NULL DEFAULT '',
    date            TEXT NOT NULL DEFAULT '',
    seller          TEXT NOT NULL DEFAULT '',
    buyer           TEXT NOT NULL DEFAULT '',
    amount          INTEGER NOT NULL DEFAULT 0 CHECK (amount >= 0),
    currency        TEXT NOT NULL DEFAULT 'CNY',
    check_code      TEXT NOT NULL DEFAULT '',
    tip             TEXT NOT NULL DEFAULT '',
    reject_reason   TEXT NOT NULL DEFAULT '',
    set_date        TEXT NOT NULL,
    update_time     TEXT NOT NULL,
    inv_type        INTEGER NOT NULL DEFAULT 0 CHECK (inv_type IN (0,1,2,3)),
    finish_date     TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_invoices_unique_ticket
    ON invoices(code, invoice_no)
    WHERE invoice_no != '';

CREATE INDEX IF NOT EXISTS idx_invoices_owner ON invoices(owner_id, inv_type);
CREATE INDEX IF NOT EXISTS idx_invoices_status ON invoices(inv_type, date);

CREATE TABLE IF NOT EXISTS id_seq (
    day  TEXT PRIMARY KEY,
    last INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS invoice_materials (
    id            TEXT PRIMARY KEY,
    invoice_id    TEXT NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
    material_type TEXT NOT NULL
                  CHECK (material_type IN ('invoice','payment','check','merged_pdf','usage')),
    filename      TEXT NOT NULL,
    path          TEXT NOT NULL,
    mime          TEXT NOT NULL,
    size          INTEGER NOT NULL CHECK (size > 0),
    sha256        TEXT NOT NULL,
    uploaded_by   TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    deleted_at    TEXT
);

CREATE INDEX IF NOT EXISTS idx_materials_invoice
    ON invoice_materials(invoice_id, material_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS cmt_log (
    idx         INTEGER PRIMARY KEY AUTOINCREMENT,
    time        TEXT NOT NULL,
    user_id     TEXT NOT NULL,
    cmt_type    INTEGER NOT NULL,
    target_type INTEGER NOT NULL DEFAULT 0,
    target_id   TEXT NOT NULL DEFAULT '',
    detail      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_cmt_log_target ON cmt_log(target_type, target_id, time);
"""


def init_db() -> None:
    with db_session() as conn:
        conn.executescript(SCHEMA_SQL)
        # Seed default admin user if users table is empty
        row = conn.execute("SELECT COUNT(*) AS cnt FROM users").fetchone()
        if row["cnt"] == 0:
            ts = now_str()
            conn.execute(
                """
                INSERT INTO users (id, pass_hash, name, status, ac_cmt, ac_check, ac_export, ac_set, ac_list, created_at, updated_at)
                VALUES (?, ?, ?, 1, 1, 1, 1, 1, 1, ?, ?)
                """,
                ("admin", hash_password("admin123"), "系统管理员", ts, ts),
            )


def next_invoice_id(conn: sqlite3.Connection) -> str:
    day = datetime.now().strftime("%Y%m%d")
    row = conn.execute(
        """
        INSERT INTO id_seq(day, last) VALUES(?, 1)
        ON CONFLICT(day) DO UPDATE SET last = last + 1
        RETURNING last
        """,
        (day,),
    ).fetchone()
    seq = row["last"]
    if seq > 9999:
        raise ValueError(f"Daily invoice id sequence exhausted for {day}")
    return f"{day}{seq:04d}"


def write_log(
    conn: sqlite3.Connection,
    user_id: str,
    cmt_type: int,
    target_type: int,
    target_id: str = "",
    detail: str = "",
) -> None:
    conn.execute(
        """
        INSERT INTO cmt_log(time, user_id, cmt_type, target_type, target_id, detail)
        VALUES (?, ?, ?, ?, ?, ?)
        """,
        (now_str(), user_id, cmt_type, target_type, target_id, detail),
    )
