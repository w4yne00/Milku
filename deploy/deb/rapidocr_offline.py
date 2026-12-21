"""Milku's local-only replacement for RapidOCR 3.10's resource downloader."""
import hashlib
import logging
from dataclasses import dataclass
from pathlib import Path


@dataclass
class DownloadFileInput:
    file_url: str
    save_path: str | Path
    logger: logging.Logger
    sha256: str | None = None
    verbose: bool = True


class DownloadFile:
    @staticmethod
    def run(input_params: DownloadFileInput):
        path = Path(input_params.save_path)
        if path.is_file() and hashlib.sha256(path.read_bytes()).hexdigest() == input_params.sha256:
            return
        raise RuntimeError(f"RapidOCR resource missing or invalid: {path}. "
                           "Downloads disabled. Verify and reinstall the Milku offline package.")
