"""Structured JSON logging configuration for the embedding sidecar."""

import json
import logging
import sys
from datetime import UTC, datetime


class JsonFormatter(logging.Formatter):
    """Formats log records as single-line JSON objects for structured ingestion."""

    def format(self, record: logging.LogRecord) -> str:
        """Format a LogRecord into a JSON string.

        Args:
            record: Standard Python LogRecord containing log metadata and message.

        Returns:
            Serialized JSON string with timestamp, level, logger, and message fields.
        """
        payload: dict[str, object] = {
            "timestamp": datetime.now(UTC).isoformat(),
            "level": record.levelname.lower(),
            "logger": record.name,
            "message": record.getMessage(),
        }
        extra = getattr(record, "extra_fields", None)
        if isinstance(extra, dict):
            payload.update(extra)
        if record.exc_info:
            payload["exception"] = self.formatException(record.exc_info)
        return json.dumps(payload)


def configure_logger(name: str, level: str = "INFO") -> logging.Logger:
    """Create and configure a structured JSON logger.

    Args:
        name: Logger name, typically the module or service identifier.
        level: Logging threshold level name (e.g., INFO, DEBUG, WARNING).

    Returns:
        Configured logging.Logger instance writing JSON to stdout.
    """
    logger = logging.getLogger(name)
    logger.setLevel(getattr(logging, level.upper(), logging.INFO))
    if not logger.handlers:
        handler = logging.StreamHandler(sys.stdout)
        handler.setFormatter(JsonFormatter())
        logger.addHandler(handler)
    logger.propagate = False
    return logger
