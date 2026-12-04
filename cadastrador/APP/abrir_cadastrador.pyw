"""Launch without a terminal; surface startup failures instead of losing them."""
import ctypes
import os
import sys
import traceback
from pathlib import Path


app_dir = Path(__file__).resolve().parent
os.chdir(app_dir)
sys.path.insert(0, str(app_dir))

if __name__ == "__main__":
    try:
        from cadastrador_app import main

        result = main()
    except (Exception, SystemExit):
        detail = traceback.format_exc()
        log_path = app_dir / "erro_inicializacao.log"
        try:
            log_path.write_text(detail, encoding="utf-8")
            message = f"Nao foi possivel abrir o cadastrador.\n\nDetalhes salvos em:\n{log_path}"
        except OSError:
            message = f"Nao foi possivel abrir o cadastrador.\n\n{detail[-2000:]}"
        ctypes.windll.user32.MessageBoxW(None, message, "Cadastrador Mundo Colore", 0x10)
        result = 1
    sys.exit(result)
