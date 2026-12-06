from pathlib import Path
import fitz  # PyMuPDF
from PIL import Image


# Landscape A4 in points (72 DPI): 297mm x 210mm
A4_LANDSCAPE_W = 842.0
A4_LANDSCAPE_H = 595.0


def _fit_rect(img_w: float, img_h: float, box: fitz.Rect) -> fitz.Rect:
    if img_w <= 0 or img_h <= 0:
        return box
    scale = min(box.width / img_w, box.height / img_h)
    w = img_w * scale
    h = img_h * scale
    x0 = box.x0 + (box.width - w) / 2.0
    y0 = box.y0 + (box.height - h) / 2.0
    return fitz.Rect(x0, y0, x0 + w, y0 + h)


def _image_size(path: Path) -> tuple[int, int]:
    with Image.open(path) as im:
        return im.size


def _insert_image_or_pdf_page(
    out_doc: fitz.Document, page: fitz.Page, file_path: Path, box: fitz.Rect
) -> None:
    ext = file_path.suffix.lower()
    if ext == ".pdf":
        src = fitz.open(str(file_path))
        try:
            if len(src) > 0:
                src_rect = src[0].rect
                target = _fit_rect(src_rect.width, src_rect.height, box)
                page.show_pdf_page(target, src, 0)
        finally:
            src.close()
    else:
        w, h = _image_size(file_path)
        target = _fit_rect(float(w), float(h), box)
        page.insert_image(target, filename=str(file_path), keep_proportion=True)


def compose_standard_pdf(
    invoice_path: Path,
    check_path: Path,
    payment_paths: list[Path],
    output_path: Path,
) -> Path:
    """Compose standardized reimbursement PDF:
    - Page 1+: Original invoice (PDF embedded directly, or image fitted on landscape A4)
    - Page 2: Landscape A4 split left (standard tax verification) / right (purchase record)
    - Page 3+: Any extra purchase record images (2 per landscape A4 page)
    """
    if not payment_paths:
        raise ValueError("至少需要 1 份购买/支付记录")

    out_doc = fitz.open()
    try:
        # 1. Page 1: Invoice
        inv_ext = invoice_path.suffix.lower()
        if inv_ext == ".pdf":
            inv_doc = fitz.open(str(invoice_path))
            try:
                out_doc.insert_pdf(inv_doc)
            finally:
                inv_doc.close()
        else:
            p1 = out_doc.new_page(width=A4_LANDSCAPE_W, height=A4_LANDSCAPE_H)
            margin = 20.0
            box = fitz.Rect(margin, margin, A4_LANDSCAPE_W - margin, A4_LANDSCAPE_H - margin)
            _insert_image_or_pdf_page(out_doc, p1, invoice_path, box)

        # 2. Page 2: Left = standard verification screenshot, Right = first purchase record
        p2 = out_doc.new_page(width=A4_LANDSCAPE_W, height=A4_LANDSCAPE_H)
        margin_x = 24.0
        margin_y = 20.0
        gap = 18.0
        col_w = (A4_LANDSCAPE_W - 2 * margin_x - gap) / 2.0
        left_box = fitz.Rect(margin_x, margin_y, margin_x + col_w, A4_LANDSCAPE_H - margin_y)
        right_box = fitz.Rect(
            margin_x + col_w + gap,
            margin_y,
            A4_LANDSCAPE_W - margin_x,
            A4_LANDSCAPE_H - margin_y,
        )

        _insert_image_or_pdf_page(out_doc, p2, check_path, left_box)
        _insert_image_or_pdf_page(out_doc, p2, payment_paths[0], right_box)

        # 3. Extra purchase records (if > 1), 2 per landscape A4 page
        extras = payment_paths[1:]
        for i in range(0, len(extras), 2):
            px = out_doc.new_page(width=A4_LANDSCAPE_W, height=A4_LANDSCAPE_H)
            _insert_image_or_pdf_page(out_doc, px, extras[i], left_box)
            if i + 1 < len(extras):
                _insert_image_or_pdf_page(out_doc, px, extras[i + 1], right_box)

        output_path.parent.mkdir(parents=True, exist_ok=True)
        tmp_path = output_path.with_suffix(".pdf.part")
        out_doc.save(str(tmp_path), deflate=True, garbage=3)
        tmp_path.replace(output_path)
        return output_path
    finally:
        out_doc.close()
