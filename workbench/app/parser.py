import re
from dataclasses import dataclass, asdict
from pathlib import Path
import fitz  # PyMuPDF


@dataclass
class ParsedInvoice:
    invoice_no: str = ""
    code: str = ""
    date: str = ""              # YYYYMMDD
    seller: str = ""
    buyer: str = ""
    amount_cents: int = 0       # 价税合计（分）
    amount_excl_tax: str = ""   # 不含税金额（元，字符串，用于专票查验）
    check_code: str = ""        # 校验码（后6位或全码）
    is_digital: bool = True

    def to_dict(self) -> dict:
        return asdict(self)


def parse_invoice_text(text: str) -> ParsedInvoice:
    res = ParsedInvoice()
    cleaned = text.replace("\u3000", " ")

    # 1. 20-digit 数电票号码
    m_20 = re.search(r"(?<!\d)(\d{20})(?!\d)", cleaned)
    if m_20:
        res.invoice_no = m_20.group(1)
        res.is_digital = True
    else:
        res.is_digital = False
        m_code = re.search(r"发票代码[：:\s]*(\d{10,12})", cleaned)
        if m_code:
            res.code = m_code.group(1)
        m_no = re.search(r"发票号码[：:\s]*(\d{8})", cleaned)
        if m_no:
            res.invoice_no = m_no.group(1)

    # 2. 开票日期 YYYY年MM月DD日 or YYYY-MM-DD
    m_date = re.search(r"(\d{4})\s*[年\-/]\s*(\d{1,2})\s*[月\-/]\s*(\d{1,2})\s*日?", cleaned)
    if m_date:
        y, mo, d = int(m_date.group(1)), int(m_date.group(2)), int(m_date.group(3))
        res.date = f"{y:04d}{mo:02d}{d:02d}"

    # 3. 校验码
    m_chk = re.search(r"校验码[：:\s]*([\d\s]{6,25})", cleaned)
    if m_chk:
        digits = re.sub(r"\s+", "", m_chk.group(1))
        if len(digits) >= 6:
            res.check_code = digits[-6:]

    # 4. 价税合计（小写）
    m_total = re.search(r"(?:价税合计|（小写）|\(小写\))[^\d¥￥]{0,20}[¥￥]\s*([\d,]+\.\d{2})", cleaned)
    if not m_total:
        # Fallback: find all ¥xx.xx and take the largest
        amounts = re.findall(r"[¥￥]\s*([\d,]+\.\d{2})", cleaned)
        if amounts:
            vals = [float(a.replace(",", "")) for a in amounts]
            res.amount_cents = int(round(max(vals) * 100))
    else:
        val = float(m_total.group(1).replace(",", ""))
        res.amount_cents = int(round(val * 100))

    # 5. 不含税金额（合计行第一个 ¥）
    m_excl = re.search(r"合\s*计[^\d¥￥]{0,20}[¥￥]\s*([\d,]+\.\d{2})", cleaned)
    if m_excl:
        res.amount_excl_tax = m_excl.group(1).replace(",", "")

    # 6. 购买方 / 销售方名称
    lines = [ln.strip() for ln in cleaned.splitlines() if ln.strip()]
    names = []
    for ln in lines:
        for m_name in re.finditer(
            r"名\s*称[：:]\s*([^\s]+?)(?=\s|$|统一社会信用代码|纳税人识别号|名\s*称)", ln
        ):
            candidate = m_name.group(1).strip()
            if candidate:
                names.append(candidate)
    if len(names) >= 1:
        res.buyer = names[0]
    if len(names) >= 2:
        res.seller = names[1]

    # Fallback: look for lines containing 有限公司 / 学院 / 商店 / 中心 when OCR splits labels & values
    if not res.buyer or not res.seller:
        tax_ids = re.findall(r"(?<!\d)[0-9A-HJ-NPQRTUWXY]{2}\d{6}[0-9A-HJ-NPQRTUWXY]{10}(?!\d)", cleaned)
        org_lines = [
            ln for ln in lines
            if any(k in ln for k in ("公司", "学院", "大学", "中心", "经营部", "工作室", "店", "厂"))
            and not ln.startswith("*")
            and "名称" not in ln
        ]
        if len(org_lines) >= 1 and not res.buyer:
            res.buyer = org_lines[0]
        if len(org_lines) >= 2 and not res.seller:
            res.seller = org_lines[1]
        elif len(tax_ids) >= 2 and len(org_lines) == 1 and not res.seller:
            res.seller = org_lines[0]

    return res


def parse_invoice_file(file_path: Path) -> ParsedInvoice:
    ext = file_path.suffix.lower()
    if ext == ".pdf":
        doc = fitz.open(str(file_path))
        try:
            text = "\n".join(page.get_text("text") for page in doc)
        finally:
            doc.close()
        return parse_invoice_text(text)
    return ParsedInvoice()
