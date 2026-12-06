import re
import sqlite3
import zipfile
from pathlib import Path

from .config import FILES_DIR

MATERIAL_FOLDER_MAP = {
    "invoice": "1_发票",
    "payment": "2_购买记录",
    "check": "3_查验",
    "merged_pdf": "4_pdf",
    "usage": "5_使用记录",
}


def _safe_name(text: str) -> str:
    cleaned = re.sub(r'[\\/:*?"<>|\s]+', "_", text.strip())
    return cleaned.strip("_") or "unknown"


def export_records_zip(
    conn: sqlite3.Connection,
    invoice_ids: list[str],
    output_zip: Path,
) -> Path:
    """Package selected invoices into a ZIP with folders:
    {invoice_no_or_id}_{seller}/
      1_发票/
      2_购买记录/
      3_查验/
      4_pdf/
      (optional) 5_使用记录/
    Fails atomically if any required material file is missing or unreadable.
    """
    if not invoice_ids:
        raise ValueError("没有可导出的记录")

    output_zip.parent.mkdir(parents=True, exist_ok=True)
    tmp_zip = output_zip.with_suffix(".zip.part")
    if tmp_zip.exists():
        tmp_zip.unlink()

    try:
        with zipfile.ZipFile(tmp_zip, "w", compression=zipfile.ZIP_DEFLATED) as zf:
            used_dirs: set[str] = set()
            for inv_id in invoice_ids:
                inv = conn.execute("SELECT * FROM invoices WHERE id = ?", (inv_id,)).fetchone()
                if not inv:
                    raise FileNotFoundError(f"记录不存在: {inv_id}")

                ticket = inv["invoice_no"] or inv["id"]
                seller = _safe_name(inv["seller"] or "未填销售方")
                base_dir = f"{_safe_name(ticket)}_{seller}"
                if base_dir in used_dirs:
                    base_dir = f"{base_dir}_{inv['id']}"
                used_dirs.add(base_dir)

                mats = conn.execute(
                    """
                    SELECT * FROM invoice_materials
                    WHERE invoice_id = ? AND deleted_at IS NULL
                    ORDER BY created_at ASC
                    """,
                    (inv_id,),
                ).fetchall()

                if not mats:
                    raise ValueError(f"记录 {inv_id} 没有任何材料")

                seen_names: dict[str, int] = {}
                for m in mats:
                    folder = MATERIAL_FOLDER_MAP.get(m["material_type"])
                    if not folder:
                        continue
                    src_file = FILES_DIR / m["path"]
                    if not src_file.is_file() or src_file.stat().st_size <= 0:
                        raise FileNotFoundError(f"材料文件缺失或为空: {m['filename']}")

                    arc_key = f"{folder}/{m['filename']}"
                    cnt = seen_names.get(arc_key, 0)
                    seen_names[arc_key] = cnt + 1
                    fname = m["filename"] if cnt == 0 else f"{Path(m['filename']).stem}_{cnt}{Path(m['filename']).suffix}"
                    zf.write(src_file, arcname=f"{base_dir}/{folder}/{fname}")

        tmp_zip.replace(output_zip)
        return output_zip
    except Exception:
        if tmp_zip.exists():
            tmp_zip.unlink()
        raise
