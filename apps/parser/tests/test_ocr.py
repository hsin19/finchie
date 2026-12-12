import os
import subprocess
import sys
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest
from PIL import Image

from finchie_parser.ocr import RapidOcr


class RenderedPage:
    """A page RapidOcr renders: 300 x 400 pixels at its scale."""

    def render(self, page_index: int, scale: float) -> Image.Image:
        return Image.new("RGB", (300, 400))


def test_a_strip_past_the_pages_edge_ends_at_it(monkeypatch: pytest.MonkeyPatch) -> None:
    shapes: list[tuple[int, ...]] = []

    def engine(image: np.ndarray) -> SimpleNamespace:
        shapes.append(image.shape)
        return SimpleNamespace(boxes=None)

    ocr = RapidOcr()
    monkeypatch.setattr(ocr, "_get_engine", lambda: engine)
    # Cropped past the page, the strip would be padded, and the recognizer reads padding as nothing.
    # From 50 pt (150 px at scale 3) to far past the 300 px page: 150 px wide.
    assert ocr.read_column(RenderedPage(), 0, 50, 10_000) == []  # type: ignore[arg-type]
    assert shapes == [(400, 150, 3)]


def test_onnxruntime_loaded_for_ocr_keeps_nothing_in_the_home_directory(tmp_path: Path) -> None:
    # Imported as it is, onnxruntime creates a device ID and an event queue in the home directory for the
    # telemetry it uploads to Microsoft; with its telemetry off it creates neither, nor the uploader. It is
    # native code, which conftest.py cannot see, so it runs in a process of its own, with a home of its own.
    home = tmp_path / "home"
    home.mkdir()
    env = {name: value for name, value in os.environ.items() if not name.startswith(("ORT_", "XDG_"))}
    subprocess.run(
        [sys.executable, "-c", "import finchie_parser.ocr, onnxruntime"],
        env={**env, "HOME": str(home)},
        timeout=60,
        check=True,
    )
    assert sorted(str(path.relative_to(home)) for path in home.rglob("*")) == []
