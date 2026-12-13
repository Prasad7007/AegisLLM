"""AegisLLM embedding sidecar package."""

import sys
from pathlib import Path

PROTO_GEN_DIR = Path(__file__).resolve().parents[3] / "proto" / "gen" / "python"
if str(PROTO_GEN_DIR) not in sys.path:
    sys.path.insert(0, str(PROTO_GEN_DIR))
