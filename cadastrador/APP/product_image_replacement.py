"""Match existing products and replace photos only after every upload succeeds."""
from __future__ import annotations

import hashlib
import json
import re
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import unquote, urlsplit

from price_extractor import parse_size_range


class ImageReplacementError(RuntimeError):
    pass


class ReplacementApiNotSupported(ImageReplacementError):
    pass


def _code(value) -> str:
    return re.sub(r"\s+", " ", str(value or "")).strip().casefold()


def _sizes(product: dict) -> tuple[str, ...]:
    values = product.get("size") or product.get("tamanhos_array") or []
    if not values:
        values = [product.get("tamanho_original") or ""]
    if isinstance(values, str):
        values = [values]
    result = set()
    for value in values:
        text = re.sub(r"^GRADE\s*", "", str(value).strip(), flags=re.I)
        text = re.sub(r"\s+(?:AO|AT[ÉE]|A)\s+", " a ", text, flags=re.I)
        _, _, expanded = parse_size_range(text)
        for size in expanded:
            normalized = _code(size)
            if normalized:
                result.add(str(int(normalized)) if normalized.isdigit() else normalized)
    return tuple(sorted(result))


def resolve_existing_product(local: dict, remote_products: list[dict]) -> dict | None:
    code = _code(local.get("produto_id") or local.get("codigo"))
    if not code:
        raise ImageReplacementError("Produto local sem codigo.")
    candidates = [product for product in remote_products if _code(product.get("produto_id")) == code]
    if not candidates:
        return None
    local_sizes = _sizes(local)
    if local_sizes:
        candidates = [product for product in candidates if not _sizes(product) or _sizes(product) == local_sizes]
    local_id = str(local.get("id") or local.get("UUID") or "")
    same_id = [product for product in candidates if str(product.get("id") or product.get("UUID") or "") == local_id and local_id]
    if len(same_id) == 1:
        candidates = same_id
    if len(candidates) != 1:
        raise ImageReplacementError("Nao foi possivel identificar um unico produto com esse codigo e grade na colecao.")
    if not (candidates[0].get("id") or candidates[0].get("UUID")):
        raise ImageReplacementError("O produto do site nao possui ID para atualizar imagens.")
    return candidates[0]


def image_identifier(value: str) -> str:
    path = urlsplit(str(value)).path
    return unquote(path).replace("\\", "/").rsplit("/", 1)[-1]


def active_image_names(product: dict) -> list[str]:
    values = []
    for field in ("images", "image_keys", "image_urls", "image", "image_url"):
        current = product.get(field) or []
        values.extend([current] if isinstance(current, str) else current)
    return list(dict.fromkeys(name for value in values if (name := image_identifier(value))))


@dataclass(frozen=True)
class ImageReplacementResult:
    product: dict
    uploaded_count: int
    already_current: bool
    journal_path: Path


def replace_existing_images(
    token: str, local: dict, remote: dict, source_dirs: list[Path], journal_dir: Path,
    *, upload_image, activate_images, progress=lambda message: None, prepare_image=None,
) -> ImageReplacementResult:
    remote_id = str(remote.get("id") or remote.get("UUID") or "")
    if not remote_id:
        raise ImageReplacementError("Produto existente sem ID.")
    names = local.get("imagem") or local.get("images") or []
    if isinstance(names, str):
        names = [names]
    if not names or not isinstance(names, list):
        raise ImageReplacementError("Produto sem imagens novas para enviar.")
    files, fingerprints = [], []
    for name in dict.fromkeys(names):
        basename = Path(str(name)).name
        path = next((directory / basename for directory in source_dirs if (directory / basename).is_file()), None)
        if path is None:
            raise ImageReplacementError(f"Imagem local nao encontrada: {basename}")
        if prepare_image is not None:
            path = Path(prepare_image(path))
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        files.append(path)
        fingerprints.append({"file": basename, "sha256": digest})
    identity = json.dumps({"product_id": remote_id, "files": fingerprints}, sort_keys=True).encode("utf-8")
    batch_id = hashlib.sha256(identity).hexdigest()[:32]
    new_names = [f"substituicao_{batch_id}_{index}{path.suffix.lower() or '.jpg'}" for index, path in enumerate(files, 1)]
    previous = active_image_names(remote)
    journal_dir.mkdir(parents=True, exist_ok=True)
    journal_path = journal_dir / f"substituicao_{batch_id}.json"
    journal = {
        "product_id": remote_id, "codigo": local.get("produto_id") or local.get("codigo"),
        "images": fingerprints, "new_images": new_names, "previous_images": previous,
        "uploaded": [], "phase": "uploading", "updated_at": "",
    }
    if journal_path.is_file():
        try:
            saved = json.loads(journal_path.read_text(encoding="utf-8"))
            if saved.get("product_id") == remote_id and saved.get("new_images") == new_names:
                journal["previous_images"] = saved.get("previous_images", previous)
        except (OSError, ValueError):
            pass

    def save(phase):
        journal["phase"] = phase
        journal["updated_at"] = datetime.now(timezone.utc).isoformat()
        temporary = journal_path.with_suffix(".tmp")
        temporary.write_text(json.dumps(journal, ensure_ascii=False, indent=2), encoding="utf-8")
        temporary.replace(journal_path)

    if previous == new_names:
        journal["uploaded"] = list(new_names)
        save("complete")
        return ImageReplacementResult(remote, 0, True, journal_path)
    # Names depend on the product and file contents. A retry finds successful
    # uploads on the server and never overwrites an old photo with new bytes.
    uploaded = 0
    save("uploading")
    for path, new_name in zip(files, new_names):
        if new_name not in previous:
            progress(f"Enviando nova foto de {local.get('produto_id') or local.get('codigo')}: {path.name}")
            upload_image(token, remote_id, path, file_name=new_name)
            uploaded += 1
        journal["uploaded"].append(new_name)
        save("uploading")
    save("activating")
    updated = activate_images(token, remote_id, new_names)
    updated = updated.get("product", updated)
    if active_image_names(updated) != new_names:
        raise ReplacementApiNotSupported("A API nao confirmou a substituicao das imagens. Publique a nova versao de products antes de tentar novamente.")
    archived = {entry.get("name") for entry in updated.get("archived_images", [])}
    if not (set(previous) - set(new_names)).issubset(archived):
        raise ReplacementApiNotSupported("A API nao confirmou o arquivamento das fotos antigas. Nenhuma conclusao foi registrada localmente.")
    save("complete")
    return ImageReplacementResult(updated, uploaded, False, journal_path)
