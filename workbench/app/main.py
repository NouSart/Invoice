import asyncio
import hashlib
import mimetypes
import shutil
import sqlite3
import uuid
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Any

from fastapi import Depends, FastAPI, File, Form, HTTPException, Response, UploadFile
from fastapi.responses import FileResponse, HTMLResponse
from pydantic import BaseModel, Field

from .auth import get_current_user, require_perm, sign_session
from .config import COOKIE_NAME, EXPORTS_DIR, FILES_DIR, MAX_UPLOAD_BYTES, WEB_DIR, ensure_dirs
from .db import (
    CMT_CONFIRM,
    CMT_CREATE,
    CMT_CREATE_USER,
    CMT_DELETE,
    CMT_EXPORT,
    CMT_LOGIN_FAIL,
    CMT_PERM_CHANGE,
    CMT_REJECT,
    CMT_SUBMIT,
    CMT_TOGGLE_USER,
    CMT_UPDATE,
    CMT_WITHDRAW,
    INV_PROCESSED,
    INV_REIMBURSED,
    INV_REVISION,
    INV_UNPROCESSED,
    TARGET_EXPORT,
    TARGET_INVOICE,
    TARGET_LOGIN,
    TARGET_USER,
    db_session,
    hash_password,
    init_db,
    next_invoice_id,
    now_str,
    verify_password,
    write_log,
)
from .exporter import export_records_zip
from .parser import parse_invoice_file
from .pdf_composer import compose_standard_pdf
from .verifier import run_browser_verification


@asynccontextmanager
async def lifespan(_app: FastAPI):
    ensure_dirs()
    init_db()
    yield


app = FastAPI(title="团队发票报销工作台 v2.0", lifespan=lifespan)


# ---------- Pydantic Schemas ----------

class LoginReq(BaseModel):
    id: str
    password: str


class PasswordReq(BaseModel):
    old_password: str
    new_password: str = Field(min_length=6, max_length=64)


class CreateUserReq(BaseModel):
    id: str = Field(min_length=2, max_length=32)
    name: str = ""
    password: str = Field(min_length=6, max_length=64)
    ac_cmt: int = 1
    ac_check: int = 0
    ac_export: int = 0
    ac_set: int = 0
    ac_list: int = 1


class UpdatePermReq(BaseModel):
    ac_cmt: int
    ac_check: int
    ac_export: int
    ac_set: int
    ac_list: int


class ToggleUserReq(BaseModel):
    status: int = Field(ge=0, le=1)


class CreateInvoiceReq(BaseModel):
    invoice_no: str = ""
    code: str = ""
    date: str = ""
    seller: str = ""
    buyer: str = ""
    amount: int = Field(default=0, ge=0)
    currency: str = "CNY"
    check_code: str = ""
    tip: str = ""


class UpdateInvoiceReq(BaseModel):
    invoice_no: str | None = None
    code: str | None = None
    date: str | None = None
    seller: str | None = None
    buyer: str | None = None
    amount: int | None = Field(default=None, ge=0)
    check_code: str | None = None
    tip: str | None = None


class RejectReq(BaseModel):
    reason: str = Field(min_length=1, max_length=500)


class BatchExportReq(BaseModel):
    inv_type: int | None = None
    invoice_ids: list[str] | None = None


# ---------- Helpers ----------

def _active_materials(conn: sqlite3.Connection, inv_id: str) -> dict[str, list[dict[str, Any]]]:
    rows = conn.execute(
        """
        SELECT * FROM invoice_materials
        WHERE invoice_id = ? AND deleted_at IS NULL
        ORDER BY created_at ASC
        """,
        (inv_id,),
    ).fetchall()
    grouped: dict[str, list[dict[str, Any]]] = {
        "invoice": [],
        "payment": [],
        "check": [],
        "merged_pdf": [],
        "usage": [],
    }
    for r in rows:
        d = dict(r)
        p = FILES_DIR / d["path"]
        d["file_ok"] = p.is_file() and p.stat().st_size > 0
        grouped.setdefault(d["material_type"], []).append(d)
    return grouped


def _save_material_file(
    conn: sqlite3.Connection,
    inv_id: str,
    material_type: str,
    filename: str,
    src_bytes: bytes | None = None,
    src_path: Path | None = None,
    uploaded_by: str = "",
) -> dict[str, Any]:
    mat_id = uuid.uuid4().hex
    ext = Path(filename).suffix.lower() or ".bin"
    rel_path = f"{inv_id}/{mat_id}{ext}"
    dest = FILES_DIR / rel_path
    dest.parent.mkdir(parents=True, exist_ok=True)

    if src_bytes is not None:
        if len(src_bytes) == 0:
            raise HTTPException(status_code=400, detail="上传文件不能为空")
        dest.write_bytes(src_bytes)
    elif src_path is not None:
        if not src_path.is_file() or src_path.stat().st_size == 0:
            raise HTTPException(status_code=400, detail="文件为空或不存在")
        shutil.copy2(src_path, dest)
    else:
        raise ValueError("Must provide src_bytes or src_path")

    data = dest.read_bytes()
    size = len(data)
    sha256 = hashlib.sha256(data).hexdigest()
    mime = mimetypes.guess_type(filename)[0] or "application/octet-stream"
    ts = now_str()

    # For merged_pdf, soft-delete previous generated PDF so there is always 1 latest standard PDF
    if material_type == "merged_pdf":
        conn.execute(
            """
            UPDATE invoice_materials SET deleted_at = ?
            WHERE invoice_id = ? AND material_type = 'merged_pdf' AND deleted_at IS NULL
            """,
            (ts, inv_id),
        )

    conn.execute(
        """
        INSERT INTO invoice_materials
          (id, invoice_id, material_type, filename, path, mime, size, sha256, uploaded_by, created_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        (mat_id, inv_id, material_type, filename, rel_path, mime, size, sha256, uploaded_by, ts),
    )
    return {
        "id": mat_id,
        "invoice_id": inv_id,
        "material_type": material_type,
        "filename": filename,
        "size": size,
    }


def _recompute_and_compose(conn: sqlite3.Connection, inv_id: str, actor_id: str) -> int:
    inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
    if not inv:
        raise HTTPException(status_code=404, detail="记录不存在")

    # Reimbursed is terminal
    if inv["inv_type"] == INV_REIMBURSED:
        return INV_REIMBURSED

    mats = _active_materials(conn, inv_id)
    has_inv = any(m["file_ok"] for m in mats["invoice"])
    has_pay = any(m["file_ok"] for m in mats["payment"])
    has_chk = any(m["file_ok"] for m in mats["check"])

    if has_inv and has_pay and has_chk:
        inv_path = FILES_DIR / mats["invoice"][0]["path"]
        chk_path = FILES_DIR / mats["check"][0]["path"]
        pay_paths = [FILES_DIR / m["path"] for m in mats["payment"] if m["file_ok"]]
        out_pdf = FILES_DIR / inv_id / "standard_merged.pdf"
        compose_standard_pdf(inv_path, chk_path, pay_paths, out_pdf)
        ticket = inv["invoice_no"] or inv["id"]
        _save_material_file(
            conn,
            inv_id=inv_id,
            material_type="merged_pdf",
            filename=f"{ticket}_报销标准件.pdf",
            src_path=out_pdf,
            uploaded_by=actor_id,
        )
        new_type = INV_PROCESSED if inv["inv_type"] != INV_REVISION else INV_REVISION
    else:
        new_type = INV_UNPROCESSED if inv["inv_type"] != INV_REVISION else INV_REVISION

    conn.execute(
        "UPDATE invoices SET inv_type = ?, update_time = ? WHERE id = ?",
        (new_type, now_str(), inv_id),
    )
    return new_type


def _assert_can_view(user: dict[str, Any], inv: sqlite3.Row) -> None:
    if user["ac_check"] or user["ac_set"]:
        return
    if user["ac_list"] and inv["owner_id"] == user["id"]:
        return
    raise HTTPException(status_code=403, detail="无权查看该记录")


# ---------- Routes ----------

@app.get("/", response_class=HTMLResponse)
def index():
    html_file = WEB_DIR / "index.html"
    if not html_file.is_file():
        return HTMLResponse("<h1>Frontend not found</h1>", status_code=404)
    return HTMLResponse(html_file.read_text(encoding="utf-8"))


@app.get("/api/health")
def health():
    return {"status": "ok"}


@app.post("/api/auth/login")
def login(req: LoginReq, response: Response):
    with db_session() as conn:
        user = conn.execute("SELECT * FROM users WHERE id = ?", (req.id,)).fetchone()
        if not user or user["status"] != 1 or not verify_password(req.password, user["pass_hash"]):
            write_log(conn, req.id, CMT_LOGIN_FAIL, TARGET_LOGIN, "", "登录失败")
            raise HTTPException(status_code=401, detail="用户名或密码错误")

        conn.execute("UPDATE users SET last_login_at = ? WHERE id = ?", (now_str(), user["id"]))
        token = sign_session(user["id"])
        response.set_cookie(COOKIE_NAME, token, httponly=True, samesite="lax")
        u = dict(user)
        u.pop("pass_hash", None)
        return {"user": u}


@app.post("/api/auth/logout")
def logout(response: Response):
    response.delete_cookie(COOKIE_NAME)
    return {"ok": True}


@app.get("/api/auth/me")
def me(user: dict[str, Any] = Depends(get_current_user)):
    u = dict(user)
    u.pop("pass_hash", None)
    return {"user": u}


@app.post("/api/auth/password")
def change_password(req: PasswordReq, user: dict[str, Any] = Depends(get_current_user)):
    if not verify_password(req.old_password, user["pass_hash"]):
        raise HTTPException(status_code=400, detail="原密码错误")
    with db_session() as conn:
        conn.execute(
            "UPDATE users SET pass_hash = ?, updated_at = ? WHERE id = ?",
            (hash_password(req.new_password), now_str(), user["id"]),
        )
    return {"ok": True}


# ---------- Admin: Users & Logs ----------

@app.get("/api/users")
def list_users(_admin: dict[str, Any] = Depends(require_perm("ac_set"))):
    with db_session() as conn:
        rows = conn.execute(
            "SELECT id, name, status, ac_cmt, ac_check, ac_export, ac_set, ac_list, created_at, last_login_at FROM users ORDER BY created_at DESC"
        ).fetchall()
        return {"items": [dict(r) for r in rows]}


@app.post("/api/users")
def create_user(req: CreateUserReq, admin: dict[str, Any] = Depends(require_perm("ac_set"))):
    with db_session() as conn:
        exists = conn.execute("SELECT 1 FROM users WHERE id = ?", (req.id,)).fetchone()
        if exists:
            raise HTTPException(status_code=409, detail="用户 ID 已存在")
        ts = now_str()
        conn.execute(
            """
            INSERT INTO users (id, pass_hash, name, status, ac_cmt, ac_check, ac_export, ac_set, ac_list, created_at, updated_at)
            VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                req.id,
                hash_password(req.password),
                req.name,
                req.ac_cmt,
                req.ac_check,
                req.ac_export,
                req.ac_set,
                req.ac_list,
                ts,
                ts,
            ),
        )
        write_log(conn, admin["id"], CMT_CREATE_USER, TARGET_USER, req.id, f"新建用户 {req.name}")
        return {"ok": True, "id": req.id}


@app.patch("/api/users/{uid}/permissions")
def update_permissions(
    uid: str, req: UpdatePermReq, admin: dict[str, Any] = Depends(require_perm("ac_set"))
):
    with db_session() as conn:
        row = conn.execute("SELECT 1 FROM users WHERE id = ?", (uid,)).fetchone()
        if not row:
            raise HTTPException(status_code=404, detail="用户不存在")
        conn.execute(
            """
            UPDATE users SET ac_cmt=?, ac_check=?, ac_export=?, ac_set=?, ac_list=?, updated_at=?
            WHERE id=?
            """,
            (req.ac_cmt, req.ac_check, req.ac_export, req.ac_set, req.ac_list, now_str(), uid),
        )
        write_log(conn, admin["id"], CMT_PERM_CHANGE, TARGET_USER, uid, "更新权限开关")
        return {"ok": True}


@app.patch("/api/users/{uid}/status")
def toggle_user_status(
    uid: str, req: ToggleUserReq, admin: dict[str, Any] = Depends(require_perm("ac_set"))
):
    with db_session() as conn:
        conn.execute(
            "UPDATE users SET status = ?, updated_at = ? WHERE id = ?",
            (req.status, now_str(), uid),
        )
        write_log(conn, admin["id"], CMT_TOGGLE_USER, TARGET_USER, uid, f"status={req.status}")
        return {"ok": True}


@app.get("/api/logs")
def list_logs(_admin: dict[str, Any] = Depends(require_perm("ac_set"))):
    with db_session() as conn:
        rows = conn.execute("SELECT * FROM cmt_log ORDER BY idx DESC LIMIT 200").fetchall()
        return {"items": [dict(r) for r in rows]}


# ---------- Invoices ----------

@app.post("/api/invoices/parse")
async def parse_uploaded_invoice(
    file: UploadFile = File(...),
    _user: dict[str, Any] = Depends(require_perm("ac_cmt")),
):
    data = await file.read()
    if not data:
        raise HTTPException(status_code=400, detail="文件为空")
    ensure_dirs()
    tmp_path = EXPORTS_DIR / f"parse_{uuid.uuid4().hex}{Path(file.filename or 'inv.pdf').suffix}"
    try:
        tmp_path.write_bytes(data)
        parsed = parse_invoice_file(tmp_path)
        return {"parsed": parsed.to_dict()}
    finally:
        if tmp_path.exists():
            tmp_path.unlink()


@app.get("/api/invoices")
def list_invoices(
    inv_type: int | None = None,
    q: str = "",
    user: dict[str, Any] = Depends(get_current_user),
):
    if not (user["ac_list"] or user["ac_check"] or user["ac_set"]):
        raise HTTPException(status_code=403, detail="无列表查看权限")

    with db_session() as conn:
        where = ["1=1"]
        params: list[Any] = []
        if not (user["ac_check"] or user["ac_set"]):
            where.append("i.owner_id = ?")
            params.append(user["id"])
        else:
            # 待修订仅 owner 可见（或自己撤回/被退回的）
            where.append("(i.inv_type != 3 OR i.owner_id = ?)")
            params.append(user["id"])

        if inv_type is not None:
            where.append("i.inv_type = ?")
            params.append(inv_type)
        if q.strip():
            like = f"%{q.strip()}%"
            where.append("(i.id LIKE ? OR i.invoice_no LIKE ? OR i.seller LIKE ?)")
            params.extend([like, like, like])

        sql = f"""
            SELECT i.*, u.name AS owner_name
            FROM invoices i
            LEFT JOIN users u ON u.id = i.owner_id
            WHERE {' AND '.join(where)}
            ORDER BY i.update_time DESC
        """
        rows = conn.execute(sql, params).fetchall()
        items = []
        for r in rows:
            d = dict(r)
            mats = _active_materials(conn, d["id"])
            d["counts"] = {k: len(v) for k, v in mats.items()}
            items.append(d)

        # Tab counts
        cnt_where = "1=1" if (user["ac_check"] or user["ac_set"]) else "owner_id = ?"
        cnt_params = [] if (user["ac_check"] or user["ac_set"]) else [user["id"]]
        cnt_rows = conn.execute(
            f"SELECT inv_type, COUNT(*) AS c FROM invoices WHERE {cnt_where} GROUP BY inv_type",
            cnt_params,
        ).fetchall()
        counts = {0: 0, 1: 0, 2: 0, 3: 0}
        for cr in cnt_rows:
            counts[cr["inv_type"]] = cr["c"]

        return {"items": items, "tab_counts": counts}


@app.post("/api/invoices")
def create_invoice(req: CreateInvoiceReq, user: dict[str, Any] = Depends(require_perm("ac_cmt"))):
    with db_session() as conn:
        if req.invoice_no.strip():
            dup = conn.execute(
                "SELECT id, owner_id FROM invoices WHERE code = ? AND invoice_no = ?",
                (req.code.strip(), req.invoice_no.strip()),
            ).fetchone()
            if dup:
                raise HTTPException(
                    status_code=409,
                    detail=f"发票号码重复，已存在报销记录 {dup['id']}（提交人：{dup['owner_id']}）",
                )

        inv_id = next_invoice_id(conn)
        ts = now_str()
        conn.execute(
            """
            INSERT INTO invoices
              (id, owner_id, invoice_no, code, date, seller, buyer, amount, currency, check_code, tip, set_date, update_time, inv_type)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                inv_id,
                user["id"],
                req.invoice_no.strip(),
                req.code.strip(),
                req.date.strip(),
                req.seller.strip(),
                req.buyer.strip(),
                req.amount,
                req.currency,
                req.check_code.strip(),
                req.tip.strip(),
                ts,
                ts,
                INV_UNPROCESSED,
            ),
        )
        write_log(conn, user["id"], CMT_CREATE, TARGET_INVOICE, inv_id, req.invoice_no.strip())
        return {"id": inv_id}


@app.get("/api/invoices/{inv_id}")
def get_invoice(inv_id: str, user: dict[str, Any] = Depends(get_current_user)):
    with db_session() as conn:
        inv = conn.execute(
            "SELECT i.*, u.name AS owner_name FROM invoices i LEFT JOIN users u ON u.id = i.owner_id WHERE i.id = ?",
            (inv_id,),
        ).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        _assert_can_view(user, inv)
        mats = _active_materials(conn, inv_id)
        return {"invoice": dict(inv), "materials": mats}


@app.patch("/api/invoices/{inv_id}")
def update_invoice(
    inv_id: str, req: UpdateInvoiceReq, user: dict[str, Any] = Depends(require_perm("ac_cmt"))
):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"] and not user["ac_set"]:
            raise HTTPException(status_code=403, detail="仅提交人可编辑")
        if inv["inv_type"] == INV_REIMBURSED:
            raise HTTPException(status_code=409, detail="已报销记录不可编辑")

        fields = req.model_dump(exclude_none=True)
        if not fields:
            return {"ok": True}

        new_no = fields.get("invoice_no", inv["invoice_no"]).strip()
        new_code = fields.get("code", inv["code"]).strip()
        if new_no:
            dup = conn.execute(
                "SELECT id FROM invoices WHERE code = ? AND invoice_no = ? AND id != ?",
                (new_code, new_no, inv_id),
            ).fetchone()
            if dup:
                raise HTTPException(status_code=409, detail=f"发票号码与记录 {dup['id']} 重复")

        sets = ", ".join(f"{k} = ?" for k in fields)
        vals = list(fields.values()) + [now_str(), inv_id]
        conn.execute(f"UPDATE invoices SET {sets}, update_time = ? WHERE id = ?", vals)
        write_log(conn, user["id"], CMT_UPDATE, TARGET_INVOICE, inv_id)
        return {"ok": True}


@app.delete("/api/invoices/{inv_id}")
def delete_invoice(inv_id: str, user: dict[str, Any] = Depends(get_current_user)):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"] and not user["ac_set"]:
            raise HTTPException(status_code=403, detail="无权删除")
        if inv["inv_type"] == INV_REIMBURSED:
            raise HTTPException(status_code=409, detail="已报销记录不可删除")

        conn.execute("DELETE FROM invoices WHERE id = ?", (inv_id,))
        write_log(conn, user["id"], CMT_DELETE, TARGET_INVOICE, inv_id)

    inv_dir = FILES_DIR / inv_id
    if inv_dir.exists():
        shutil.rmtree(inv_dir, ignore_errors=True)
    return {"ok": True}


# ---------- Materials, Verification & PDF Composition ----------

@app.post("/api/invoices/{inv_id}/materials")
async def upload_material(
    inv_id: str,
    material_type: str = Form(...),
    file: UploadFile = File(...),
    user: dict[str, Any] = Depends(require_perm("ac_cmt")),
):
    if material_type not in ("invoice", "payment", "check", "usage"):
        raise HTTPException(status_code=400, detail="非法材料类型")
    data = await file.read()
    if len(data) == 0 or len(data) > MAX_UPLOAD_BYTES:
        raise HTTPException(status_code=400, detail="文件为空或超过 50MB 限制")

    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"] and not user["ac_set"]:
            raise HTTPException(status_code=403, detail="仅提交人可上传材料")
        if inv["inv_type"] == INV_REIMBURSED:
            raise HTTPException(status_code=409, detail="已报销记录不可修改材料")

        saved = _save_material_file(
            conn,
            inv_id=inv_id,
            material_type=material_type,
            filename=file.filename or "upload.bin",
            src_bytes=data,
            uploaded_by=user["id"],
        )
        new_type = _recompute_and_compose(conn, inv_id, user["id"])
        write_log(conn, user["id"], CMT_UPDATE, TARGET_INVOICE, inv_id, f"上传 {material_type}")
        return {"material": saved, "inv_type": new_type}


@app.get("/api/materials/{mat_id}/download")
def download_material(mat_id: str, user: dict[str, Any] = Depends(get_current_user)):
    with db_session() as conn:
        mat = conn.execute(
            "SELECT * FROM invoice_materials WHERE id = ? AND deleted_at IS NULL", (mat_id,)
        ).fetchone()
        if not mat:
            raise HTTPException(status_code=404, detail="材料不存在")
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (mat["invoice_id"],)).fetchone()
        _assert_can_view(user, inv)
        file_path = FILES_DIR / mat["path"]
        if not file_path.is_file():
            raise HTTPException(status_code=404, detail="磁盘文件缺失")
        return FileResponse(path=file_path, filename=mat["filename"], media_type=mat["mime"])


@app.delete("/api/materials/{mat_id}")
def delete_material(mat_id: str, user: dict[str, Any] = Depends(require_perm("ac_cmt"))):
    with db_session() as conn:
        mat = conn.execute(
            "SELECT * FROM invoice_materials WHERE id = ? AND deleted_at IS NULL", (mat_id,)
        ).fetchone()
        if not mat:
            raise HTTPException(status_code=404, detail="材料不存在")
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (mat["invoice_id"],)).fetchone()
        if inv["owner_id"] != user["id"] and not user["ac_set"]:
            raise HTTPException(status_code=403, detail="无权删除材料")
        if inv["inv_type"] == INV_REIMBURSED:
            raise HTTPException(status_code=409, detail="已报销记录不可删除材料")

        conn.execute(
            "UPDATE invoice_materials SET deleted_at = ? WHERE id = ?", (now_str(), mat_id)
        )
        new_type = _recompute_and_compose(conn, inv["id"], user["id"])
        write_log(conn, user["id"], CMT_UPDATE, TARGET_INVOICE, inv["id"], f"删除 {mat['material_type']}")
        return {"ok": True, "inv_type": new_type}


@app.post("/api/invoices/{inv_id}/verify-browser")
async def verify_in_browser(
    inv_id: str,
    user: dict[str, Any] = Depends(require_perm("ac_cmt")),
):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"] and not user["ac_set"]:
            raise HTTPException(status_code=403, detail="仅提交人可发起查验")
        if inv["inv_type"] == INV_REIMBURSED:
            raise HTTPException(status_code=409, detail="已报销记录不可修改")
        if not inv["invoice_no"]:
            raise HTTPException(status_code=400, detail="请先填写或解析发票号码")

        # Determine kjje field for inv-veri.chinatax.gov.cn
        # 数电票(20位): 价税合计（元）; 普票有校验码: 后6位; 专票: 不含税金额
        kjje = inv["check_code"] or f"{inv['amount'] / 100:.2f}"
        out_png = FILES_DIR / inv_id / f"verify_{uuid.uuid4().hex[:8]}.png"
        invoice_no = inv["invoice_no"]
        code = inv["code"]
        date_str = inv["date"]
        mats = _active_materials(conn, inv_id)
        inv_file_path = FILES_DIR / mats["invoice"][0]["path"] if mats["invoice"] else None

    try:
        saved_verify_path = await asyncio.to_thread(
            run_browser_verification,
            invoice_no,
            code,
            date_str,
            kjje,
            out_png,
            180,
            inv_file_path,
        )
    except TimeoutError as exc:
        raise HTTPException(status_code=408, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=f"浏览器查验失败: {exc}") from exc

    with db_session() as conn:
        verify_ext = saved_verify_path.suffix.lower() or ".png"
        saved = _save_material_file(
            conn,
            inv_id=inv_id,
            material_type="check",
            filename=f"{invoice_no}_国税查验{verify_ext}",
            src_path=saved_verify_path,
            uploaded_by=user["id"],
        )
        new_type = _recompute_and_compose(conn, inv_id, user["id"])
        write_log(conn, user["id"], CMT_UPDATE, TARGET_INVOICE, inv_id, "国税浏览器查验截图")
        return {"material": saved, "inv_type": new_type}


@app.post("/api/invoices/{inv_id}/compose-pdf")
def recompose_pdf(inv_id: str, user: dict[str, Any] = Depends(require_perm("ac_cmt"))):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        new_type = _recompute_and_compose(conn, inv_id, user["id"])
        return {"ok": True, "inv_type": new_type}


# ---------- State Machine ----------

@app.post("/api/invoices/{inv_id}/withdraw")
def withdraw_invoice(inv_id: str, user: dict[str, Any] = Depends(require_perm("ac_cmt"))):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"]:
            raise HTTPException(status_code=403, detail="仅提交人可撤回")
        if inv["inv_type"] not in (INV_UNPROCESSED, INV_PROCESSED):
            raise HTTPException(status_code=409, detail="当前状态不可撤回")

        conn.execute(
            "UPDATE invoices SET inv_type = ?, update_time = ? WHERE id = ?",
            (INV_REVISION, now_str(), inv_id),
        )
        write_log(conn, user["id"], CMT_WITHDRAW, TARGET_INVOICE, inv_id)
        return {"inv_type": INV_REVISION}


@app.post("/api/invoices/{inv_id}/submit")
def submit_revision(inv_id: str, user: dict[str, Any] = Depends(require_perm("ac_cmt"))):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["owner_id"] != user["id"]:
            raise HTTPException(status_code=403, detail="仅提交人可重新提交")
        if inv["inv_type"] != INV_REVISION:
            raise HTTPException(status_code=409, detail="仅待修订状态可提交")

        conn.execute(
            "UPDATE invoices SET inv_type = ?, reject_reason = '', update_time = ? WHERE id = ?",
            (INV_UNPROCESSED, now_str(), inv_id),
        )
        new_type = _recompute_and_compose(conn, inv_id, user["id"])
        write_log(conn, user["id"], CMT_SUBMIT, TARGET_INVOICE, inv_id)
        return {"inv_type": new_type}


@app.post("/api/invoices/{inv_id}/confirm")
def confirm_reimbursement(inv_id: str, user: dict[str, Any] = Depends(require_perm("ac_check"))):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["inv_type"] != INV_PROCESSED:
            raise HTTPException(status_code=409, detail="仅已处理记录可执行最终确认")

        mats = _active_materials(conn, inv_id)
        if not (
            any(m["file_ok"] for m in mats["invoice"])
            and any(m["file_ok"] for m in mats["payment"])
            and any(m["file_ok"] for m in mats["check"])
            and any(m["file_ok"] for m in mats["merged_pdf"])
        ):
            raise HTTPException(status_code=409, detail="材料不完整或缺少标准合成PDF，无法确认报销")

        ts = now_str()
        conn.execute(
            "UPDATE invoices SET inv_type = ?, finish_date = ?, update_time = ? WHERE id = ?",
            (INV_REIMBURSED, ts, ts, inv_id),
        )
        write_log(conn, user["id"], CMT_CONFIRM, TARGET_INVOICE, inv_id)
        return {"inv_type": INV_REIMBURSED, "finish_date": ts}


@app.post("/api/invoices/{inv_id}/reject")
def reject_invoice(
    inv_id: str, req: RejectReq, user: dict[str, Any] = Depends(require_perm("ac_check"))
):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        if inv["inv_type"] != INV_PROCESSED:
            raise HTTPException(status_code=409, detail="仅已处理记录可退回修订")

        conn.execute(
            "UPDATE invoices SET inv_type = ?, reject_reason = ?, update_time = ? WHERE id = ?",
            (INV_REVISION, req.reason.strip(), now_str(), inv_id),
        )
        write_log(conn, user["id"], CMT_REJECT, TARGET_INVOICE, inv_id, req.reason.strip())
        return {"inv_type": INV_REVISION}


# ---------- ZIP Export ----------

@app.get("/api/invoices/{inv_id}/export-zip")
def export_single_zip(inv_id: str, user: dict[str, Any] = Depends(require_perm("ac_export"))):
    with db_session() as conn:
        inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
        if not inv:
            raise HTTPException(status_code=404, detail="记录不存在")
        ticket = inv["invoice_no"] or inv["id"]
        zip_path = EXPORTS_DIR / f"{ticket}_{now_str()}.zip"
        try:
            export_records_zip(conn, [inv_id], zip_path)
        except (ValueError, FileNotFoundError) as exc:
            raise HTTPException(status_code=400, detail=str(exc)) from exc
        write_log(conn, user["id"], CMT_EXPORT, TARGET_EXPORT, inv_id, zip_path.name)
        return FileResponse(path=zip_path, filename=zip_path.name, media_type="application/zip")


@app.post("/api/exports")
def export_batch_zip(req: BatchExportReq, user: dict[str, Any] = Depends(require_perm("ac_export"))):
    with db_session() as conn:
        if req.invoice_ids:
            ids = req.invoice_ids
            label = "批量"
        elif req.inv_type is not None:
            rows = conn.execute(
                "SELECT id FROM invoices WHERE inv_type = ? ORDER BY update_time DESC",
                (req.inv_type,),
            ).fetchall()
            ids = [r["id"] for r in rows]
            names = {0: "未处理", 1: "已处理", 2: "已报销"}
            label = names.get(req.inv_type, "导出")
        else:
            raise HTTPException(status_code=400, detail="请指定导出类别或记录 ID")

        if not ids:
            raise HTTPException(status_code=400, detail="该类别暂无记录")

        zip_path = EXPORTS_DIR / f"{label}_{now_str()}.zip"
        try:
            export_records_zip(conn, ids, zip_path)
        except (ValueError, FileNotFoundError) as exc:
            raise HTTPException(status_code=400, detail=str(exc)) from exc
        write_log(conn, user["id"], CMT_EXPORT, TARGET_EXPORT, ",".join(ids), zip_path.name)
        return FileResponse(path=zip_path, filename=zip_path.name, media_type="application/zip")
