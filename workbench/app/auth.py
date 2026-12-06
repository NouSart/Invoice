import base64
import hashlib
import hmac
import json
import time
from typing import Any

from fastapi import Depends, HTTPException, Request

from .config import COOKIE_NAME, SECRET_KEY
from .db import db_session

SESSION_TTL_SECONDS = 7 * 24 * 3600


def sign_session(user_id: str) -> str:
    payload = json.dumps({"uid": user_id, "exp": int(time.time()) + SESSION_TTL_SECONDS})
    b64 = base64.urlsafe_b64encode(payload.encode("utf-8")).decode("ascii")
    sig = hmac.new(SECRET_KEY.encode("utf-8"), b64.encode("ascii"), hashlib.sha256).hexdigest()
    return f"{b64}.{sig}"


def verify_session(token: str) -> str | None:
    try:
        b64, sig = token.split(".", 1)
        expected = hmac.new(
            SECRET_KEY.encode("utf-8"), b64.encode("ascii"), hashlib.sha256
        ).hexdigest()
        if not hmac.compare_digest(sig, expected):
            return None
        data = json.loads(base64.urlsafe_b64decode(b64.encode("ascii")).decode("utf-8"))
        if int(data.get("exp", 0)) < int(time.time()):
            return None
        return str(data.get("uid", ""))
    except Exception:
        return None


def get_current_user(request: Request) -> dict[str, Any]:
    token = request.cookies.get(COOKIE_NAME)
    if not token:
        raise HTTPException(status_code=401, detail="未登录")
    uid = verify_session(token)
    if not uid:
        raise HTTPException(status_code=401, detail="会话无效或已过期")
    with db_session() as conn:
        row = conn.execute("SELECT * FROM users WHERE id = ?", (uid,)).fetchone()
        if not row or row["status"] != 1:
            raise HTTPException(status_code=401, detail="账号不存在或已禁用")
        return dict(row)


def require_perm(perm_field: str):
    def _checker(user: dict[str, Any] = Depends(get_current_user)) -> dict[str, Any]:
        if not user.get(perm_field):
            raise HTTPException(status_code=403, detail=f"缺少权限: {perm_field}")
        return user
    return _checker
