"""gRPC embedding server backed by fastembed ONNX Runtime."""

from __future__ import annotations

import os
import signal
import time
from collections.abc import Iterable
from concurrent import futures
from typing import Protocol

import embed_pb2
import embed_pb2_grpc
import grpc
from fastembed import TextEmbedding

from embedder.logger import configure_logger


class EmbeddingModel(Protocol):
    """Protocol defining the minimal embedding interface required by the gRPC servicer."""

    def embed(self, documents: list[str]) -> Iterable[Iterable[float]]:
        """Compute embedding vectors for a batch of input documents.

        Args:
            documents: List of input text strings to encode.

        Returns:
            Iterable of embedding vectors convertible to Python float lists.
        """
        ...


class EmbedderServicer(embed_pb2_grpc.EmbedderServiceServicer):
    """gRPC servicer implementing EmbedderService RPCs."""

    def __init__(self, model: EmbeddingModel) -> None:
        """Initialize the servicer with a loaded embedding model.

        Args:
            model: An EmbeddingModel instance capable of encoding text strings.
        """
        self._model = model
        self._logger = configure_logger("aegis.embedder", os.getenv("LOG_LEVEL", "INFO"))

    def Embed(
        self,
        request: embed_pb2.EmbedRequest,
        context: grpc.ServicerContext,
    ) -> embed_pb2.EmbedResponse:
        """Compute a 384-dimensional float32 embedding for the given text.

        Args:
            request: EmbedRequest containing the input text to vectorize.
            context: gRPC ServicerContext for status codes and cancellation.

        Returns:
            EmbedResponse containing the float32 vector, dimension count, and latency in ms.
        """
        text = request.text.strip()
        if not text:
            context.set_code(grpc.StatusCode.INVALID_ARGUMENT)
            context.set_details("text must not be empty")
            return embed_pb2.EmbedResponse()

        start = time.perf_counter()
        vectors = list(self._model.embed([text]))
        first_vec = [float(x) for x in vectors[0]]
        latency_ms = int((time.perf_counter() - start) * 1000)

        self._logger.info(
            "computed embedding",
            extra={
                "extra_fields": {
                    "dimensions": len(first_vec),
                    "latency_ms": latency_ms,
                }
            },
        )
        return embed_pb2.EmbedResponse(
            vector=first_vec,
            dimensions=len(first_vec),
            latency_ms=latency_ms,
        )


def serve(port: int = 50051, model_name: str = "BAAI/bge-small-en-v1.5") -> None:
    """Start the gRPC embedding server and block until termination signal.

    Args:
        port: TCP port to bind the gRPC server on.
        model_name: HuggingFace/FastEmbed model identifier to load on CPU.
    """
    logger = configure_logger("aegis.embedder", os.getenv("LOG_LEVEL", "INFO"))
    logger.info("loading embedding model", extra={"extra_fields": {"model": model_name}})
    model = TextEmbedding(model_name=model_name)
    list(model.embed(["warmup"]))

    server = grpc.server(futures.ThreadPoolExecutor(max_workers=8))
    embed_pb2_grpc.add_EmbedderServiceServicer_to_server(EmbedderServicer(model), server)
    server.add_insecure_port(f"[::]:{port}")
    server.start()
    logger.info("embedder gRPC server started", extra={"extra_fields": {"port": port}})

    def _handle_shutdown(signum: int, _frame: object) -> None:
        logger.info("shutting down embedder", extra={"extra_fields": {"signal": signum}})
        server.stop(grace=5)

    signal.signal(signal.SIGINT, _handle_shutdown)
    signal.signal(signal.SIGTERM, _handle_shutdown)
    server.wait_for_termination()


if __name__ == "__main__":
    configured_port = int(os.getenv("EMBEDDER_PORT", "50051"))
    serve(port=configured_port)
