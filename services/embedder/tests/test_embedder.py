"""Unit tests for the AegisLLM gRPC embedding servicer."""

from __future__ import annotations

from unittest.mock import MagicMock

import embed_pb2
import grpc

from embedder.server import EmbedderServicer


class FakeEmbeddingModel:
    """Deterministic fake embedding model for unit testing."""

    def embed(self, documents: list[str]) -> list[list[float]]:
        """Return a fixed 384-dimensional vector for each input document.

        Args:
            documents: List of input text strings.

        Returns:
            List of 384-element float vectors.
        """
        return [[0.1] * 384 for _ in documents]


def test_embed_returns_384_dimensions() -> None:
    """Verify Embed returns a 384-dim vector and non-negative latency."""
    servicer = EmbedderServicer(model=FakeEmbeddingModel())
    ctx = MagicMock(spec=grpc.ServicerContext)

    response = servicer.Embed(embed_pb2.EmbedRequest(text="What is Redis?"), ctx)

    assert response.dimensions == 384
    assert len(response.vector) == 384
    assert response.latency_ms >= 0
    ctx.set_code.assert_not_called()


def test_embed_rejects_empty_text() -> None:
    """Verify Embed sets INVALID_ARGUMENT when input text is blank."""
    servicer = EmbedderServicer(model=FakeEmbeddingModel())
    ctx = MagicMock(spec=grpc.ServicerContext)

    response = servicer.Embed(embed_pb2.EmbedRequest(text="   "), ctx)

    assert response.dimensions == 0
    ctx.set_code.assert_called_once_with(grpc.StatusCode.INVALID_ARGUMENT)
