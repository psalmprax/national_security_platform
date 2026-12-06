"""In-process metrics for the analysis pipeline.

Every number reported by /pipeline-status comes from here and is recorded as
alerts are actually analysed. Nothing is simulated.
"""

from __future__ import annotations

import threading
import time
from collections import deque
from dataclasses import dataclass, field
from typing import Deque, Dict, Optional


def _percentile(values, pct: float) -> Optional[float]:
    if not values:
        return None
    ordered = sorted(values)
    k = (len(ordered) - 1) * pct
    lo = int(k)
    hi = min(lo + 1, len(ordered) - 1)
    return ordered[lo] + (ordered[hi] - ordered[lo]) * (k - lo)


@dataclass
class TierStats:
    """Counters and recent latencies for one analysis tier."""

    name: str
    description: str
    completed: int = 0
    failed: int = 0
    skipped: int = 0
    last_run_at: Optional[float] = None
    last_success_at: Optional[float] = None
    last_error: Optional[str] = None
    last_error_at: Optional[float] = None
    latencies_ms: Deque[float] = field(default_factory=lambda: deque(maxlen=500))

    def snapshot(self) -> Dict:
        lat = list(self.latencies_ms)
        return {
            "name": self.name,
            "description": self.description,
            "completed": self.completed,
            "failed": self.failed,
            "skipped": self.skipped,
            "last_run_at": self.last_run_at,
            "last_success_at": self.last_success_at,
            "last_error": self.last_error,
            "last_error_at": self.last_error_at,
            "latency_ms": {
                "p50": _percentile(lat, 0.5),
                "p95": _percentile(lat, 0.95),
                "samples": len(lat),
            },
        }


class PipelineMetrics:
    """Thread-safe recorder shared by the gRPC servicer and background review tasks."""

    def __init__(self) -> None:
        self._lock = threading.Lock()
        self.started_at = time.time()
        self.tiers: Dict[str, TierStats] = {
            "tier1": TierStats("Keyword and entity extraction", "spaCy model, runs on every report"),
            "tier2": TierStats("LLM deep analysis", "Refines severity when an LLM provider is configured"),
            "persist": TierStats("Write-back", "Stores scores and keywords on the alert"),
        }
        self.in_flight = 0

    def start(self) -> float:
        with self._lock:
            self.in_flight += 1
        return time.perf_counter()

    def finish(self, tier: str, started: float, ok: bool = True, error: Optional[str] = None) -> None:
        elapsed_ms = (time.perf_counter() - started) * 1000
        now = time.time()
        with self._lock:
            self.in_flight = max(0, self.in_flight - 1)
            t = self.tiers[tier]
            t.last_run_at = now
            if ok:
                t.completed += 1
                t.last_success_at = now
                t.latencies_ms.append(elapsed_ms)
            else:
                t.failed += 1
                t.last_error = (error or "error")[:200]
                t.last_error_at = now

    def skip(self, tier: str) -> None:
        with self._lock:
            self.tiers[tier].skipped += 1

    def snapshot(self, **extra) -> Dict:
        with self._lock:
            data = {
                "started_at": self.started_at,
                "uptime_sec": round(time.time() - self.started_at, 1),
                "in_flight": self.in_flight,
                "tiers": {k: v.snapshot() for k, v in self.tiers.items()},
            }
        data.update(extra)
        return data


metrics = PipelineMetrics()
