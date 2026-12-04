"""Remove visible R$ price spans from upload copies, preserving source files."""
from __future__ import annotations

import hashlib
import json
import re
import shutil
from dataclasses import dataclass
from pathlib import Path
from statistics import median


CLEANER_VERSION = 1
PRICE_RE = re.compile(r"R\s*\$\s*\d+(?:[. ]\d{3})*(?:[,.]\d{2})?\b|R\s*S\s*\d+(?:\.\d{3})*[,.]\d{2}\b", re.I)
MARKER_RE = re.compile(r"R\s*\$", re.I)


class PriceRemovalError(RuntimeError):
    pass


@dataclass(frozen=True)
class PriceRemovalResult:
    image_path: Path
    prices_removed: int
    cached: bool = False


def price_boxes(words: list[dict]) -> list[tuple[int, int, int, int]]:
    """Locate only currency + amount, leaving neighboring product text intact."""
    rows = []
    for word in sorted(words, key=lambda w: (w["top"], w["x0"])):
        center = (word["top"] + word["bottom"]) / 2
        height = word["bottom"] - word["top"]
        row = next((row for row in rows if abs(row[0] - center) <= max(2, height * .55)), None)
        if row is None:
            rows.append([center, [word]])
        else:
            row[1].append(word)
    boxes = []
    for _, row in rows:
        row.sort(key=lambda w: w["x0"])
        pieces, offsets, position = [], [], 0
        for word in row:
            text = str(word["text"]).strip()
            if not text:
                continue
            pieces.append(text)
            offsets.append((position, position + len(text), word))
            position += len(text) + 1
        text = " ".join(pieces)
        matches = list(PRICE_RE.finditer(text))
        for marker in MARKER_RE.finditer(text):
            if not any(match.start() <= marker.start() and match.end() > marker.end() for match in matches):
                raise PriceRemovalError("Foi encontrado R$, mas o valor não ficou legível. Confira a imagem antes de enviar.")
        for match in matches:
            selected = [word for start, end, word in offsets if start < match.end() and end > match.start()]
            # Do not remove an entire merged word containing another field.
            first = next((start for start, end, word in offsets if word is selected[0]), None)
            last = next((end for start, end, word in offsets if word is selected[-1]), None)
            if first != match.start() or last != match.end():
                raise PriceRemovalError("Preço junto a outro texto sem separação. Confira o recorte antes de enviar.")
            if min(word.get("confidence", 100) for word in selected) < 40:
                raise PriceRemovalError("Preço com baixa confiança na leitura. Confira a imagem antes de enviar.")
            for left, right in zip(selected, selected[1:]):
                if right["x0"] - left["x1"] > max(left["bottom"]-left["top"], right["bottom"]-right["top"]) * 4:
                    raise PriceRemovalError("Símbolo R$ e valor muito afastados. Confira a imagem antes de enviar.")
            boxes.append((int(min(w["x0"] for w in selected)), int(min(w["top"] for w in selected)), int(max(w["x1"] for w in selected) + 1), int(max(w["bottom"] for w in selected) + 1)))
    return list(dict.fromkeys(boxes))


def _ocr_words(image, *, header_only=False) -> list[dict]:
    from PIL import Image, ImageOps
    from precoce_catalog_extractor import _configure_ocr

    engine = _configure_ocr()
    languages = engine.get_languages(config="")
    lang = "+".join(language for language in ("por", "eng") if language in languages)
    if not lang:
        raise PriceRemovalError("Instale o idioma por ou eng do Tesseract para verificar os preços.")
    scale = max(1, min(4, 2000 / image.width))
    raster = ImageOps.autocontrast(image.convert("RGB").resize((round(image.width * scale), round(image.height * scale)), Image.Resampling.LANCZOS))
    crop = (0, 0, raster.width, round(raster.height * .4)) if header_only else (0, 0, raster.width, raster.height)
    data = engine.image_to_data(raster.crop(crop), lang=lang, config="--psm 6" if header_only else "--psm 11", output_type=engine.Output.DICT)
    return [{
        "text": text, "x0": data["left"][i] / scale, "x1": (data["left"][i] + data["width"][i]) / scale,
        "top": data["top"][i] / scale, "bottom": (data["top"][i] + data["height"][i]) / scale,
        "confidence": float(data["conf"][i]),
    } for i, text in enumerate(data["text"]) if text.strip()]


def cover_price_boxes(image, boxes):
    """Cover text with a color sampled from its immediate surrounding border."""
    from PIL import ImageDraw

    cleaned = image.copy()
    rgb = image.convert("RGB")
    draw = ImageDraw.Draw(cleaned)
    merged = []
    for box in boxes:
        for index, other in enumerate(merged):
            overlap = max(0, min(box[2], other[2])-max(box[0], other[0])) * max(0, min(box[3], other[3])-max(box[1], other[1]))
            area = min((box[2]-box[0])*(box[3]-box[1]), (other[2]-other[0])*(other[3]-other[1]))
            if area > 0 and overlap / area > .5:
                merged[index] = (min(box[0], other[0]), min(box[1], other[1]), max(box[2], other[2]), max(box[3], other[3]))
                break
        else:
            merged.append(box)
    for x0, top, x1, bottom in merged:
        pad = max(2, round((bottom-top) * .16))
        x0, top, x1, bottom = max(0, x0-pad), max(0, top-pad), min(image.width-1, x1+pad), min(image.height-1, bottom+pad)
        pixels = []
        for x in range(max(0, x0-2), min(image.width, x1+3)):
            for y in (max(0, top-2), min(image.height-1, bottom+2)):
                pixels.append(rgb.getpixel((x, y)))
        for y in range(top, bottom+1):
            for x in (max(0, x0-2), min(image.width-1, x1+2)):
                pixels.append(rgb.getpixel((x, y)))
        color = tuple(round(median(pixel[channel] for pixel in pixels)) for channel in range(3))
        if cleaned.mode == "RGBA":
            color += (round(median(image.getchannel("A").crop((x0, top, x1+1, bottom+1)).tobytes())),)
        draw.rectangle((x0, top, x1, bottom), fill=color)
    return cleaned, len(merged)


def prepare_price_free_image(source: str | Path, cache_dir: str | Path) -> PriceRemovalResult:
    from PIL import Image, ImageOps

    source, cache_dir = Path(source), Path(cache_dir)
    content_hash = hashlib.sha256(source.read_bytes()).hexdigest()
    stem = f"sem_preco_v{CLEANER_VERSION}_{content_hash[:24]}"
    cache_dir.mkdir(parents=True, exist_ok=True)
    report_path = cache_dir / f"{stem}.json"
    if report_path.is_file():
        try:
            report = json.loads(report_path.read_text(encoding="utf-8"))
            candidate = cache_dir / Path(report["image"]).name
            if candidate.is_file() and report["source_sha256"] == content_hash and report["version"] == CLEANER_VERSION:
                return PriceRemovalResult(candidate, report["prices_removed"], True)
        except (OSError, ValueError, KeyError):
            pass
    try:
        with Image.open(source) as original:
            original = ImageOps.exif_transpose(original)
            image = original.convert("RGBA" if "A" in original.getbands() or "transparency" in original.info else "RGB")
        boxes = price_boxes(_ocr_words(image))
        # Sparse OCR is best for photos; a separate upper-header pass helps
        # small white letters over colored catalog backgrounds.
        boxes += price_boxes(_ocr_words(image, header_only=True))
        cleaned, count = cover_price_boxes(image, boxes)
        if count:
            extension = ".png" if cleaned.mode == "RGBA" else ".jpg"
            output = cache_dir / f"{stem}{extension}"
            if extension == ".jpg":
                cleaned.save(output, "JPEG", quality=95, optimize=True)
            else:
                cleaned.save(output, "PNG")
        else:
            output = cache_dir / f"{stem}{source.suffix.lower()}"
            shutil.copy2(source, output)
        if hashlib.sha256(source.read_bytes()).hexdigest() != content_hash:
            raise PriceRemovalError("A imagem foi alterada durante a limpeza. Tente novamente.")
        report_path.write_text(json.dumps({"version": CLEANER_VERSION, "source_sha256": content_hash, "image": output.name, "prices_removed": count, "boxes": boxes}, ensure_ascii=False, indent=2), encoding="utf-8")
        return PriceRemovalResult(output, count)
    except PriceRemovalError:
        raise
    except Exception as exc:
        raise PriceRemovalError(f"Não foi possível verificar/remover preços de {source.name}: {exc}") from exc
