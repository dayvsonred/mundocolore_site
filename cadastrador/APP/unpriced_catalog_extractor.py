"""Read photos from a separate catalog, using existing site products as data."""
from __future__ import annotations

import json
import hashlib
import math
import re
import uuid
from datetime import datetime
from pathlib import Path
from statistics import median

from precoce_catalog_extractor import GRADE_RE, PricedCatalogResult, _configure_ocr, _lines, _page_raster, _pdf_identity, _write_report_excel, card_boxes
from price_extractor import ExtractionError, parse_size_range
from price_image_cleaner import _ocr_words
from product_image_replacement import ImageReplacementError, resolve_existing_product

UNPRICED_READER_VERSION = 2


def _code(text):
    return re.sub(r"\s+", "", str(text or "")).casefold()


def _existing_cost(product):
    value = product.get("cost_price")
    if value is None:
        value = product.get("preco_custo")
    if value is None or value == "":
        return None
    try:
        if isinstance(value, str):
            value = value.replace("R$", "").strip()
            if "," in value:
                value = value.replace(".", "").replace(",", ".")
        value = float(value)
        return value if math.isfinite(value) else None
    except (ValueError, TypeError):
        return None


def _identify(lines, codes, remote_products):
    found = {}
    grade = []
    for line in lines:
        text = re.sub(r"^(?:C[ÓO]DIGO|REF(?:ER[ÊE]NCIA)?\.?)\s*[:\-]?\s*", "", line["text"], flags=re.I)
        tokens = line.get("words") or [{"text": token, "confidence": line.get("confidence", 100)} for token in text.split()]
        for start in range(len(tokens)):
            for end in range(start+1, min(len(tokens), start+9)+1):
                selected = tokens[start:end]
                candidate = _code("".join(word["text"] for word in selected))
                if candidate not in codes:
                    continue
                # Never silently strip a letter prefix to match a numeric ID.
                if candidate.isdigit() and start and re.fullmatch(r"[A-Za-z][A-Za-z0-9]{0,5}", tokens[start-1]["text"]) and tokens[start-1]["text"].upper() not in ("CODIGO", "REF"):
                    continue
                for code in codes[candidate]:
                    confidence = min(word.get("confidence", 100) for word in selected)
                    found[code] = min(found.get(code, 100), confidence)
        match = GRADE_RE.search(text)
        if match:
            size = re.sub(r"\s+(?:AO|AT[ÉE]|A)\s+", " a ", match.group(1), flags=re.I)
            grade = [str(value) for value in parse_size_range(size)[2]]
    if not found:
        return None
    if len(found) != 1:
        raise ImageReplacementError("Mais de um codigo na mesma regiao. Revise a separacao das fotos.")
    code, confidence = next(iter(found.items()))
    if confidence < 75:
        raise ImageReplacementError(f"Codigo {code} com baixa confianca no OCR. Revise a imagem.")
    local = {"produto_id": code}
    if grade:
        local["size"] = grade
    return resolve_existing_product(local, remote_products)


def _has_product_label(lines):
    return any(GRADE_RE.search(line["text"]) or re.fullmatch(r"(?:[A-Z][A-Z0-9]{0,5}\s*)?\d{4,8}", line["text"], re.I) for line in lines)


def _footer_ocr_lines(image):
    """Try the lower-right label first, then a tighter view for tiny fonts."""
    from PIL import Image, ImageOps

    engine = _configure_ocr()
    languages = engine.get_languages(config="")
    lang = "+".join(language for language in ("por", "eng") if language in languages)
    if not lang:
        raise ExtractionError("Instale o idioma por ou eng do Tesseract para ler os codigos.")
    for left, top in ((.40, .82), (.65, .94)):
        x0, y0 = round(image.width*left), round(image.height*top)
        crop = image.crop((x0, y0, image.width, image.height)).convert("RGB")
        scale = min(8, max(1, 1500/crop.width))
        raster = ImageOps.autocontrast(crop.resize((round(crop.width*scale), round(crop.height*scale)), Image.Resampling.LANCZOS))
        data = engine.image_to_data(raster, lang=lang, config="--psm 6", output_type=engine.Output.DICT)
        words = [{
            "text": text, "x0": x0 + data["left"][index]/scale,
            "x1": x0 + (data["left"][index]+data["width"][index])/scale,
            "top": y0 + data["top"][index]/scale,
            "bottom": y0 + (data["top"][index]+data["height"][index])/scale,
            "confidence": float(data["conf"][index]),
        } for index, text in enumerate(data["text"]) if text.strip()]
        yield _lines(words)


def _words_for_card(words, box, boxes):
    """Assign native captions just below/right of a photo to that photo only."""
    x0, top, x1, bottom = box
    result = []
    for word in words:
        x, y = (word["x0"]+word["x1"])/2, (word["top"]+word["bottom"])/2
        if x0 <= x <= x1 and top <= y <= bottom:
            result.append(word)
            continue
        candidates = [b for b in boxes if b[0]+(b[2]-b[0])*.4 <= x <= b[2]+min(15, (b[2]-b[0])*.08) and b[1]+(b[3]-b[1])*.8 <= y <= b[3]+min(28, (b[3]-b[1])*.1)]
        if candidates and min(candidates, key=lambda b: abs(y-b[3]) + max(0, x-b[2])) == box:
            result.append(word)
    return result


def _read_photo(crop, native, codes, remote_products):
    lines = _lines(native)
    remote = _identify(lines, codes, remote_products)
    if remote is not None or _has_product_label(lines):
        return remote, lines, "texto_pdf"
    attempts, errors = list(lines), []
    for footer in _footer_ocr_lines(crop):
        attempts.extend(footer)
        try:
            remote = _identify(footer, codes, remote_products)
            if remote is not None:
                return remote, footer, "ocr_rodape_direito"
        except ImageReplacementError as exc:
            errors.append(exc)
    full = _lines(_ocr_words(crop))
    attempts.extend(full)
    try:
        remote = _identify(full, codes, remote_products)
        if remote is not None:
            return remote, full, "ocr_imagem"
    except ImageReplacementError as exc:
        errors.append(exc)
    if errors:
        raise errors[0]
    return None, attempts, "nao_identificado"


def process_unpriced_catalog_images(pdf_path, output_dir, collection_name, remote_products, start_page=None, end_page=None, progress=None):
    import pdfplumber

    if not remote_products:
        raise ExtractionError("Nenhum produto cadastrado nesta marca e colecao. Cadastre os dados antes de substituir as fotos.")
    path, out = Path(pdf_path), Path(output_dir)
    if not path.is_file():
        raise ExtractionError(f"PDF nao encontrado: {path}")
    identity = _pdf_identity(path)
    codes = {}
    for product in remote_products:
        code = str(product.get("produto_id") or "").strip()
        if code:
            codes.setdefault(_code(code), set()).add(code)
    out.mkdir(parents=True, exist_ok=True)
    image_dir = out / "IMAGEMS"
    image_dir.mkdir(exist_ok=True)
    run_id = uuid.uuid4().hex[:16]
    records, reviews, warnings, ignored = {}, [], [], []
    with pdfplumber.open(path) as pdf:
        start, end = start_page or 1, end_page or len(pdf.pages)
        if start < 1 or end < start or end > len(pdf.pages):
            raise ExtractionError("Intervalo de paginas invalido.")
        for page_number in range(start, end + 1):
            if progress:
                progress(f"Buscando fotos pelos códigos · página {page_number} de {end}")
            page = pdf.pages[page_number - 1]
            raster = _page_raster(page)
            words = page.extract_words() or []
            found = 0
            boxes = card_boxes(page, raster)
            typical_area = median((b[2]-b[0])*(b[3]-b[1]) for b in boxes) if boxes else 0
            unidentified = []
            for position, box in enumerate(boxes, 1):
                x0, top, x1, bottom = box
                native = _words_for_card(words, box, boxes)
                crop = raster.crop((round(x0/page.width*raster.width), round(top/page.height*raster.height), round(x1/page.width*raster.width), round(bottom/page.height*raster.height)))
                try:
                    remote, lines, reading = _read_photo(crop, native, codes, remote_products)
                    if remote is None:
                        if _has_product_label(lines):
                            reviews.append({"pagina": page_number, "posicao": position, "revisar": "Codigo nao encontrado entre os produtos cadastrados desta colecao", "texto": " | ".join(line["text"] for line in lines)})
                            found += 1
                        else:
                            unidentified.append((position, (x1-x0)*(bottom-top)))
                        continue
                    found += 1
                    remote_id = str(remote.get("id") or remote.get("UUID"))
                    if remote_id not in records:
                        records[remote_id] = {
                            "UUID": remote_id, "id": remote_id, "produto_id": remote["produto_id"], "codigo": remote["produto_id"],
                            "codigo_b": remote.get("codigo_b"), "descricao": remote.get("description") or remote.get("name") or "",
                            "tamanho_original": remote.get("tamanho_original") or ", ".join(str(size) for size in remote.get("size", [])),
                            "size": list(remote.get("size") or []), "preco_custo": _existing_cost(remote),
                            "imagem": [], "somente_imagens": True, "nome_tabela": collection_name,
                            "pagina": page_number, "posicao": position, "fontes_imagens": [],
                        }
                    record = records[remote_id]
                    key = hashlib.sha256(remote_id.encode("utf-8")).hexdigest()[:16]
                    name = f"fotos_{run_id}_{key}_{len(record['imagem'])+1}.jpg"
                    # Use this catalog's own card, without trimming a price header
                    # or borrowing positions from another PDF.
                    crop.save(image_dir / name, "JPEG", quality=92)
                    record["imagem"].append(name)
                    record["fontes_imagens"].append({"imagem": name, "pagina": page_number, "posicao": position, "bbox": list(box), "leitura_codigo": reading})
                except (ImageReplacementError, OSError, RuntimeError) as exc:
                    found += 1
                    reviews.append({"pagina": page_number, "posicao": position, "revisar": str(exc)})
            if not found:
                ignored.append(page_number)
            elif len(boxes) > 1:
                for position, area in unidentified:
                    if typical_area * .6 <= area <= typical_area * 1.6:
                        reviews.append({"pagina": page_number, "posicao": position, "revisar": "Quadro de produto sem codigo legivel. Confira o rodape direito da foto."})
    stat = path.stat()
    if (stat.st_size, stat.st_mtime_ns) != (identity["size"], identity["mtime_ns"]):
        raise ExtractionError("O PDF foi alterado durante a leitura. Tente novamente.")
    records = list(records.values())
    stamp = datetime.now().strftime("%Y%m%d_%H%M%S_%f")
    prefix = re.sub(r"[^A-Za-z0-9_-]+", "_", collection_name).strip("_")
    output = out / f"{prefix}_produtos_com_imagens_v1_{stamp}.json" if records else None
    if output:
        output.write_text(json.dumps(records, ensure_ascii=False, indent=2), encoding="utf-8")
    report = {"modo": "images_only", "paginas_ignoradas": ignored, "avisos": warnings, "revisar": reviews, "produtos_prontos": len(records)}
    report_path = out / f"{prefix}_v1_revisao_{stamp}.json"
    report_path.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    excel = out / f"{prefix}_v1_conferencia_{stamp}.xlsx"
    _write_report_excel(excel, records, reviews, ignored, warnings)
    session_path = out / f"{prefix}_v1_sessao_{stamp}.json"
    session_path.write_text(json.dumps({
        "version": 1, "image_reader_version": UNPRICED_READER_VERSION, "source_mode": "images_only", "pdf": identity, "collection": collection_name,
        "start_page": start, "end_page": end, "records": records, "report": report,
        "report_json_path": str(report_path.resolve()), "excel_path": str(excel.resolve()),
        "data_json_path": str(output.resolve()) if output else str(report_path.resolve()),
        "output_json_path": str(output.resolve()) if output else None,
    }, ensure_ascii=False, indent=2), encoding="utf-8")
    return PricedCatalogResult(records, output, report_path, excel, image_dir, len(reviews), ignored, warnings, "images_only", output, session_path)
