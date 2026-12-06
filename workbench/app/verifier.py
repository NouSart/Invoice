from pathlib import Path
import base64
from playwright.sync_api import sync_playwright, TimeoutError as PlaywrightTimeout

from .config import DATA_DIR


TAX_VERIFY_URL = "https://inv-veri.chinatax.gov.cn/"
DEBUG_LOG = DATA_DIR / "verifier_debug.log"


def _log_debug(msg: str) -> None:
    try:
        DEBUG_LOG.parent.mkdir(parents=True, exist_ok=True)
        with DEBUG_LOG.open("a", encoding="utf-8") as f:
            f.write(msg + "\n")
    except Exception:
        pass


def _find_target_with_inputs(page, timeout_ms: int = 20_000):
    """Wait until an invoice input (#fphm or an input next to '发票号码') is visible."""
    selectors = [
        "#fphm",
        "xpath=//tr[contains(., '发票号码')]//input",
        "xpath=//*[contains(text(), '发票号码')]/following::input[1]",
    ]
    elapsed = 0
    step = 400
    while elapsed < timeout_ms:
        for container in [page, *page.frames]:
            for sel in selectors:
                try:
                    loc = container.locator(sel)
                    if loc.count() > 0 and loc.first.is_visible():
                        return container
                except Exception:
                    pass
        page.wait_for_timeout(step)
        elapsed += step
    return page


def _fill_first_match(target, selectors: list[str], value: str, label: str) -> bool:
    if not value:
        return False
    for sel in selectors:
        try:
            loc = target.locator(sel)
            if loc.count() > 0 and loc.first.is_visible():
                el = loc.first
                try:
                    el.evaluate("node => node.removeAttribute('readonly')")
                except Exception:
                    pass
                el.click()
                el.fill(value)
                for ev in ("input", "keyup", "change", "blur"):
                    try:
                        el.dispatch_event(ev)
                    except Exception:
                        pass
                _log_debug(f"Filled {label} via {sel}: {value}")
                return True
        except Exception as exc:
            _log_debug(f"Failed {label} via {sel}: {exc}")
    _log_debug(f"No match found for {label}")
    return False


def _try_import_invoice_file(page, target, invoice_file: Path | None) -> bool:
    """Click the green '导入' button on inv-veri.chinatax.gov.cn to import PDF/OFD/XML directly."""
    if not invoice_file or not invoice_file.is_file():
        return False
    if invoice_file.suffix.lower() not in (".pdf", ".ofd", ".xml"):
        return False
    try:
        # Case 1: hidden <input type="file"> already in DOM
        file_inputs = target.locator("input[type='file']")
        if file_inputs.count() > 0:
            file_inputs.first.set_input_files(str(invoice_file))
            page.wait_for_timeout(1000)
            _log_debug(f"Imported invoice file directly via input[type=file]: {invoice_file.name}")
            return True

        # Case 2: click '导入' button -> either opens native filechooser or reveals a dialog with input[type='file']
        import_btn = target.locator(
            "button:has-text('导入'), a:has-text('导入'), div:text-is('导入'), span:text-is('导入')"
        ).first
        if import_btn.count() == 0 or not import_btn.is_visible():
            return False

        try:
            with page.expect_file_chooser(timeout=2000) as fc_info:
                import_btn.click()
            fc_info.value.set_files(str(invoice_file))
            page.wait_for_timeout(1000)
            _log_debug(f"Imported invoice file via filechooser: {invoice_file.name}")
            return True
        except PlaywrightTimeout:
            # Check if a dialog with input[type='file'] appeared after clicking 导入
            page.wait_for_timeout(500)
            for container in (page, target):
                fi = container.locator("input[type='file']")
                if fi.count() > 0:
                    fi.first.set_input_files(str(invoice_file))
                    page.wait_for_timeout(1000)
                    _log_debug(f"Imported invoice file via dialog input[type=file]: {invoice_file.name}")
                    return True
            return False
    except Exception as exc:
        _log_debug(f"Direct 导入 failed (will fallback to field fill): {exc}")
        return False


def run_browser_verification(
    invoice_no: str,
    code: str,
    date_yyyymmdd: str,
    kjje: str,
    output_path: Path,
    timeout_seconds: int = 180,
    invoice_file: Path | None = None,
) -> Path:
    """Open Edge browser to inv-veri.chinatax.gov.cn, import invoice file (or auto-fill fields),
    pause for the human user to enter the CAPTCHA and click 查验,
    then click 打印 -> 下载 to get the official standard verification PDF (or clean screenshot).
    Returns the actual saved file path (.pdf if downloaded, .png if screenshot).
    """
    output_path.parent.mkdir(parents=True, exist_ok=True)
    tmp_png = output_path.with_name(f"{output_path.stem}.part.png")
    _log_debug(f"--- New verification: no={invoice_no}, code={code}, date={date_yyyymmdd}, kjje={kjje} ---")

    with sync_playwright() as p:
        try:
            browser = p.chromium.launch(channel="msedge", headless=False)
        except Exception:
            browser = p.chromium.launch(headless=False)

        context = browser.new_context(
            viewport={"width": 1280, "height": 1050},
            ignore_https_errors=True,
            accept_downloads=True,
        )
        page = context.new_page()
        downloads = []
        context.on("page", lambda new_pg: new_pg.on("download", lambda d: downloads.append(d)))
        page.on("download", lambda d: downloads.append(d))
        try:
            page.goto(TAX_VERIFY_URL, wait_until="domcontentloaded", timeout=30_000)

            target = _find_target_with_inputs(page, timeout_ms=20_000)

            # 1. Try direct file import via green "导入" button first
            imported = _try_import_invoice_file(page, target, invoice_file)

            # 2. Fill any remaining fields (or all fields if import wasn't used)
            if not imported:
                _fill_first_match(
                    target,
                    ["#fpdm", "xpath=//tr[contains(., '发票代码')]//input", "xpath=//*[contains(text(), '发票代码')]/following::input[1]"],
                    code,
                    "fpdm",
                )
                page.wait_for_timeout(150)

                _fill_first_match(
                    target,
                    ["#fphm", "xpath=//tr[contains(., '发票号码')]//input", "xpath=//*[contains(text(), '发票号码')]/following::input[1]"],
                    invoice_no,
                    "fphm",
                )
                page.wait_for_timeout(300)

                _fill_first_match(
                    target,
                    ["#kprq", "xpath=//tr[contains(., '开票日期')]//input", "xpath=//*[contains(text(), '开票日期')]/following::input[1]"],
                    date_yyyymmdd,
                    "kprq",
                )
                try:
                    page.keyboard.press("Escape")
                except Exception:
                    pass
                page.wait_for_timeout(200)

                _fill_first_match(
                    target,
                    [
                        "#kjje",
                        "xpath=//*[contains(text(), '价税合计') or contains(text(), '开票金额') or contains(text(), '校验码')]/following::input[1]",
                    ],
                    kjje,
                    "kjje",
                )
                page.wait_for_timeout(150)

            # Focus CAPTCHA input
            for sel in ["#yzm", "xpath=//*[contains(text(), '验证码')]/following::input[1]"]:
                try:
                    loc = target.locator(sel)
                    if loc.count() > 0 and loc.first.is_visible():
                        loc.first.click()
                        break
                except Exception:
                    pass

            # Wait for verification result modal / detail view across all pages & frames
            deadline_ms = timeout_seconds * 1000
            elapsed = 0
            step = 500
            result_container = None
            result_page = page
            markers = ["当日查验次数", "查验时间", "发票详情", "特别提示"]

            while elapsed < deadline_ms:
                for pg in list(context.pages):
                    if pg.is_closed():
                        continue
                    for container in [pg, *pg.frames]:
                        for txt in markers:
                            try:
                                loc = container.get_by_text(txt)
                                if loc.count() > 0 and loc.first.is_visible():
                                    result_container = container
                                    result_page = pg
                                    _log_debug(f"Detected result marker '{txt}' on {pg.url}")
                                    break
                            except Exception:
                                pass
                        if result_container is not None:
                            break
                    if result_container is not None:
                        break
                if result_container is not None:
                    break
                page.wait_for_timeout(step)
                elapsed += step

            if result_container is None:
                _log_debug("Timed out waiting for verification result")
                raise TimeoutError(
                    f"等待国税查验结果超时（{timeout_seconds}秒），请确认已完成验证码输入并点击查验。"
                )

            result_page.wait_for_timeout(800)

            # Step A: Click '打印' (with window.print stubbed) and use CDP Page.printToPDF to save official PDF!
            try:
                print_btn = None
                for c in (result_container, result_page):
                    btn = c.locator("button:has-text('打印'), a:has-text('打印'), span:text-is('打印')").first
                    if btn.count() > 0 and btn.is_visible():
                        print_btn = btn
                        break
                if print_btn is not None:
                    # Prevent native OS print dialog from popping up and blocking
                    for pg in list(context.pages):
                        try:
                            pg.evaluate("window._origPrint = window.print; window.print = () => { window.__printCalled = true; };")
                        except Exception:
                            pass
                    print_btn.click()
                    _log_debug("Clicked 打印 button")
                    result_page.wait_for_timeout(1000)

                    # Use the active print page (latest opened page if 打印 opened a new tab, else result_page)
                    print_pg = list(context.pages)[-1] if context.pages else result_page
                    try:
                        print_pg.emulate_media(media="print")
                    except Exception:
                        pass

                    # Isolate only the clean verification detail card on white background (hide overlay, background & buttons)
                    try:
                        isolated = print_pg.evaluate(
                            """() => {
                                const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
                                let node, targetEl = null;
                                while ((node = walker.nextNode())) {
                                    if (node.nodeValue && node.nodeValue.includes('当日查验次数')) {
                                        targetEl = node.parentElement;
                                        break;
                                    }
                                }
                                if (!targetEl) return false;
                                let card = null, cur = targetEl;
                                while (cur && cur !== document.body) {
                                    const r = cur.getBoundingClientRect();
                                    const txt = cur.innerText || '';
                                    if (r.width >= 550 && r.height >= 400 && (txt.includes('价税合计') || txt.includes('开票人') || txt.includes('特别提示'))) {
                                        card = cur;
                                        if (r.width < window.innerWidth * 0.95) break;
                                    }
                                    cur = cur.parentElement;
                                }
                                if (!card) return false;
                                let p = card;
                                while (p && p !== document.body) {
                                    const parent = p.parentElement;
                                    if (parent) {
                                        for (const sib of parent.children) {
                                            if (sib !== p) sib.style.setProperty('display', 'none', 'important');
                                        }
                                    }
                                    p.style.setProperty('position', 'static', 'important');
                                    p.style.setProperty('overflow', 'visible', 'important');
                                    p.style.setProperty('max-height', 'none', 'important');
                                    p.style.setProperty('height', 'auto', 'important');
                                    p.style.setProperty('width', '100%', 'important');
                                    p.style.setProperty('max-width', 'none', 'important');
                                    p.style.setProperty('margin', '0', 'important');
                                    p.style.setProperty('padding', '0', 'important');
                                    p.style.setProperty('background', '#fff', 'important');
                                    p.style.setProperty('box-shadow', 'none', 'important');
                                    p = parent;
                                }
                                document.body.style.setProperty('background', '#fff', 'important');
                                for (const el of card.querySelectorAll('button, a, [class*="close"]')) {
                                    const t = (el.innerText || '').trim();
                                    if (['打印', '关闭', '×'].includes(t) || el.className.toString().includes('close')) {
                                        el.style.setProperty('display', 'none', 'important');
                                    }
                                }
                                return true;
                            }"""
                        )
                        _log_debug(f"Print DOM isolated: {isolated}")
                    except Exception as exc:
                        _log_debug(f"Print DOM isolation failed: {exc}")

                    print_pg.wait_for_timeout(400)

                    cdp = context.new_cdp_session(print_pg)
                    pdf_res = cdp.send(
                        "Page.printToPDF",
                        {
                            "printBackground": True,
                            "preferCSSPageSize": True,
                            "marginTop": 0.4,
                            "marginBottom": 0.4,
                            "marginLeft": 0.4,
                            "marginRight": 0.4,
                        },
                    )
                    pdf_bytes = base64.b64decode(pdf_res["data"])
                    if len(pdf_bytes) > 1024:
                        final_pdf = output_path.with_suffix(".pdf")
                        final_pdf.write_bytes(pdf_bytes)
                        _log_debug(f"Saved official print-to-PDF via CDP: {final_pdf.name} ({len(pdf_bytes)} bytes)")
                        return final_pdf
            except Exception as exc:
                _log_debug(f"CDP printToPDF flow failed (will fallback to screenshot): {exc}")

            # Step B: Fallback to clean verification card screenshot
            captured = False
            for container in (result_container, result_page):
                for sel in [
                    ".t-dialog",
                    "[role='dialog']",
                    ".el-dialog",
                    ".ant-modal-content",
                    ".modal-content",
                    ".ui-dialog",
                    "#dialog-body",
                    "#print_area",
                ]:
                    try:
                        box = container.locator(sel)
                        if box.count() > 0 and box.first.is_visible():
                            bb = box.first.bounding_box()
                            if bb and bb["width"] >= 500 and bb["height"] >= 350:
                                box.first.screenshot(path=str(tmp_png))
                                _log_debug(f"Captured clean screenshot via {sel} ({bb['width']}x{bb['height']})")
                                captured = True
                                break
                    except Exception as exc:
                        _log_debug(f"Screenshot via {sel} failed: {exc}")
                if captured:
                    break

            if not captured:
                # Walk up from '当日查验次数' to find the full verification detail card (width>=550, height>=420)
                bbox = None
                try:
                    bbox = result_container.evaluate(
                        """() => {
                            const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
                            let node;
                            let targetEl = null;
                            while ((node = walker.nextNode())) {
                                if (node.nodeValue && node.nodeValue.includes('当日查验次数')) {
                                    targetEl = node.parentElement;
                                    break;
                                }
                            }
                            if (!targetEl) return null;
                            let cur = targetEl;
                            let best = null;
                            while (cur && cur !== document.body) {
                                const r = cur.getBoundingClientRect();
                                const txt = cur.innerText || '';
                                if (r.width >= 550 && r.height >= 420 && (txt.includes('特别提示') || txt.includes('价税合计') || txt.includes('发票详情'))) {
                                    best = { x: Math.max(0, r.left), y: Math.max(0, r.top), width: r.width, height: r.height };
                                    // Stop at the first modal-sized card (not full-screen overlay)
                                    if (r.width < window.innerWidth * 0.95 && r.height < window.innerHeight * 0.95) {
                                        return best;
                                    }
                                }
                                cur = cur.parentElement;
                            }
                            return best;
                        }"""
                    )
                except Exception as exc:
                    _log_debug(f"DOM bbox walk failed: {exc}")

                if bbox and bbox.get("width", 0) >= 500 and bbox.get("height", 0) >= 350:
                    result_page.screenshot(path=str(tmp_png), clip=bbox)
                    _log_debug(f"Captured clean screenshot via DOM bbox {bbox}")
                else:
                    result_page.screenshot(path=str(tmp_png), full_page=False)
                    _log_debug("Captured fallback full viewport screenshot")

            final_png = output_path.with_suffix(".png")
            tmp_png.replace(final_png)
            return final_png
        finally:
            context.close()
            browser.close()
