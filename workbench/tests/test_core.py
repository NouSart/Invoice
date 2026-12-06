import io
import zipfile
from pathlib import Path
import fitz
from PIL import Image
import pytest
from fastapi.testclient import TestClient

from app.parser import parse_invoice_text
from app.pdf_composer import compose_standard_pdf


def _make_sample_pdf(path: Path) -> Path:
    doc = fitz.open()
    page = doc.new_page(width=842, height=595)
    page.insert_text((72, 72), "电子发票（普通发票）")
    page.insert_text((72, 110), "发票号码：26312000006295965931")
    page.insert_text((72, 140), "开票日期：2026年10月08日")
    page.insert_text((72, 170), "名称：中国计量大学现代科技学院")
    page.insert_text((72, 200), "名称：上海皓琦磁性材料有限公司")
    page.insert_text((72, 240), "价税合计（小写）¥58.80")
    doc.save(str(path))
    doc.close()
    return path


def _make_sample_png(path: Path, color: tuple[int, int, int], size=(600, 900)) -> Path:
    img = Image.new("RGB", size, color=color)
    img.save(path, format="PNG")
    return path


def test_parse_digital_invoice_text():
    sample = """
    电子发票（普通发票）
    发票号码：26312000006295965931
    开票日期：2026年10月08日
    名称：中国计量大学现代科技学院
    名称：上海皓琦磁性材料有限公司
    合 计 ¥52.04 ¥6.76
    价税合计（大写） 伍拾捌圆捌角整 （小写）¥58.80
    """
    parsed = parse_invoice_text(sample)
    assert parsed.is_digital is True
    assert parsed.invoice_no == "26312000006295965931"
    assert parsed.code == ""
    assert parsed.date == "20261008"
    assert parsed.amount_cents == 5880
    assert parsed.buyer == "中国计量大学现代科技学院"
    assert parsed.seller == "上海皓琦磁性材料有限公司"


def test_compose_standard_pdf(tmp_path: Path):
    inv = _make_sample_pdf(tmp_path / "inv.pdf")
    chk = _make_sample_png(tmp_path / "chk.png", (200, 220, 255), (800, 600))
    pay1 = _make_sample_png(tmp_path / "pay1.png", (255, 220, 200), (500, 1000))
    out = tmp_path / "out.pdf"

    compose_standard_pdf(inv, chk, [pay1], out)
    assert out.is_file()
    doc = fitz.open(str(out))
    assert len(doc) == 2
    assert round(doc[1].rect.width) == 842
    assert round(doc[1].rect.height) == 595
    doc.close()

    # With 2 payment images -> 3 pages
    pay2 = _make_sample_png(tmp_path / "pay2.png", (220, 255, 220), (500, 1000))
    out2 = tmp_path / "out2.pdf"
    compose_standard_pdf(inv, chk, [pay1, pay2], out2)
    doc2 = fitz.open(str(out2))
    assert len(doc2) == 3
    doc2.close()


def test_end_to_end_api(tmp_path: Path, monkeypatch: pytest.MonkeyPatch):
    import app.config as cfg
    import app.db as db_mod
    import app.exporter as exp_mod
    import app.main as main_mod

    data_dir = tmp_path / "data"
    monkeypatch.setattr(cfg, "DATA_DIR", data_dir)
    monkeypatch.setattr(cfg, "DB_PATH", data_dir / "app.db")
    monkeypatch.setattr(cfg, "FILES_DIR", data_dir / "files")
    monkeypatch.setattr(cfg, "EXPORTS_DIR", data_dir / "exports")
    monkeypatch.setattr(db_mod, "DB_PATH", data_dir / "app.db")
    monkeypatch.setattr(exp_mod, "FILES_DIR", data_dir / "files")
    monkeypatch.setattr(main_mod, "FILES_DIR", data_dir / "files")
    monkeypatch.setattr(main_mod, "EXPORTS_DIR", data_dir / "exports")

    inv_pdf = _make_sample_pdf(tmp_path / "inv.pdf")
    chk_png = _make_sample_png(tmp_path / "chk.png", (200, 220, 255))
    pay_png = _make_sample_png(tmp_path / "pay.png", (255, 220, 200))

    with TestClient(main_mod.app) as client:
        # 1. Login as admin
        r = client.post("/api/auth/login", json={"id": "admin", "password": "admin123"})
        assert r.status_code == 200

        # 2. Parse invoice PDF
        with inv_pdf.open("rb") as f:
            r = client.post("/api/invoices/parse", files={"file": ("inv.pdf", f, "application/pdf")})
        assert r.status_code == 200
        assert r.json()["parsed"]["invoice_no"] == "26312000006295965931"

        # 3. Create invoice
        payload = {
            "invoice_no": "26312000006295965931",
            "code": "",
            "date": "20261008",
            "seller": "上海皓琦磁性材料有限公司",
            "buyer": "中国计量大学现代科技学院",
            "amount": 5880,
        }
        r = client.post("/api/invoices", json=payload)
        assert r.status_code == 200
        inv_id = r.json()["id"]

        # 4. Duplicate invoice_no blocked (409)
        r_dup = client.post("/api/invoices", json=payload)
        assert r_dup.status_code == 409

        # 5. Upload 1_发票, 2_购买记录, 3_查验 -> auto-generates 4_pdf & becomes 已处理 (1)
        for mtype, fpath, mime in [
            ("invoice", inv_pdf, "application/pdf"),
            ("payment", pay_png, "image/png"),
            ("check", chk_png, "image/png"),
        ]:
            with fpath.open("rb") as f:
                r = client.post(
                    f"/api/invoices/{inv_id}/materials",
                    data={"material_type": mtype},
                    files={"file": (fpath.name, f, mime)},
                )
            assert r.status_code == 200
        assert r.json()["inv_type"] == 1

        # 6. Export 4-item ZIP
        r_zip = client.get(f"/api/invoices/{inv_id}/export-zip")
        assert r_zip.status_code == 200
        with zipfile.ZipFile(io.BytesIO(r_zip.content)) as zf:
            names = zf.namelist()
            assert any("/1_发票/" in n for n in names)
            assert any("/2_购买记录/" in n for n in names)
            assert any("/3_查验/" in n for n in names)
            assert any("/4_pdf/" in n for n in names)

        # 7. Reject with reason -> 待修订 (3) -> resubmit -> confirm -> 已报销 (2)
        r_rej = client.post(f"/api/invoices/{inv_id}/reject", json={"reason": "查验截图模糊"})
        assert r_rej.status_code == 200
        assert r_rej.json()["inv_type"] == 3

        r_sub = client.post(f"/api/invoices/{inv_id}/submit")
        assert r_sub.status_code == 200
        assert r_sub.json()["inv_type"] == 1

        r_ok = client.post(f"/api/invoices/{inv_id}/confirm")
        assert r_ok.status_code == 200
        assert r_ok.json()["inv_type"] == 2

        # 8. Reimbursed is terminal: cannot edit or delete
        r_del = client.delete(f"/api/invoices/{inv_id}")
        assert r_del.status_code == 409
