import os
from pathlib import Path


def data_directory() -> Path:
    override = os.environ.get("THERMAL_DASHBOARD_DATA")
    path = Path(override) if override else Path(os.environ.get("LOCALAPPDATA", str(Path.home()))) / "ThermalPrinterDashboard"
    path.mkdir(parents=True, exist_ok=True)
    return path
