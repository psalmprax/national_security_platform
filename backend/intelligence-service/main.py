import asyncio
import os
import logging
from typing import Dict

import asyncpg
from fastapi import FastAPI, Response
from prometheus_client import generate_latest, CONTENT_TYPE_LATEST
import uvicorn
import grpc_server

from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.resources import Resource
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor

from nlp_analyzer import deep_analyze
from llm_provider import get_llm_provider
from pipeline_metrics import metrics

# Initialize Logging
logging.basicConfig(level=logging.INFO)
logger = logging.getLogger("INTELLIGENCE_SERVICE")

# OpenTelemetry Setup
resource = Resource.create({"service.name": "intelligence-service"})
provider = TracerProvider(resource=resource)
processor = BatchSpanProcessor(OTLPSpanExporter(endpoint=os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://jaeger:4317"), insecure=True))
provider.add_span_processor(processor)
trace.set_tracer_provider(provider)

app = FastAPI(title="National Security Intelligence Service")
FastAPIInstrumentor.instrument_app(app)

# Tier 2 (LLM) is optional and only runs when LLM_PROVIDER is configured.
llm = get_llm_provider()
LLM_PROVIDER = os.getenv("LLM_PROVIDER", "none").lower()
LLM_MODEL = os.getenv("LOCAL_LLM_MODEL", "llama3.2") if LLM_PROVIDER in ("local", "ollama") else (
    "llama-3.2-3b-preview" if LLM_PROVIDER == "groq" else None
)


@app.on_event("startup")
async def startup_event():
    database_url = os.getenv("DATABASE_URL")
    app.state.db_pool = None
    if not database_url:
        logger.error("❌ DATABASE_URL not set. Analysis results will not be persisted.")
    else:
        try:
            app.state.db_pool = await asyncpg.create_pool(database_url)
            logger.info("✅ Connected to CockroachDB")
        except Exception as e:
            logger.error(f"❌ Failed to connect to database: {e}")

    # Analysis arrives over gRPC from core-api with the plaintext report. Alerts
    # published on NATS carry encrypted content, so they are not analysed here.
    app.state.grpc_server = await grpc_server.serve(
        db_pool=app.state.db_pool,
        on_analysed=run_deep_analysis if llm else None,
    )


@app.on_event("shutdown")
async def shutdown_event():
    if getattr(app.state, "db_pool", None):
        await app.state.db_pool.close()
    if hasattr(app.state, "grpc_server"):
        await app.state.grpc_server.stop(0)


async def run_deep_analysis(alert_id: str, content: str, tier1: Dict):
    """Tier 2: ask the configured LLM to refine severity, and store the result."""
    started = metrics.start()
    try:
        result = await deep_analyze(content)
    except Exception as e:
        metrics.finish("tier2", started, ok=False, error=str(e))
        logger.error(f"Tier 2 analysis failed for {alert_id}: {e}")
        return

    refined = result.get("refined_severity") if isinstance(result, dict) else None
    if not isinstance(refined, (int, float)) or not 0 <= refined <= 1:
        metrics.finish("tier2", started, ok=False, error=result.get("error", "no refined_severity returned") if isinstance(result, dict) else "invalid response")
        return
    metrics.finish("tier2", started)

    actors = [f"ACTOR:{a}" for a in (result.get("threat_actors") or []) if isinstance(a, str)][:5]
    pool = getattr(app.state, "db_pool", None)
    if pool:
        try:
            async with pool.acquire() as conn:
                await conn.execute(
                    "UPDATE alerts SET severity_score = $1, risk_keywords = array_cat(risk_keywords, $2::STRING[]) WHERE id = $3",
                    float(refined), actors, alert_id,
                )
            logger.info(f"🤖 Tier 2 refined alert {alert_id} severity to {refined}")
        except Exception as e:
            logger.error(f"❌ Failed to store Tier 2 result for {alert_id}: {e}")


@app.get("/")
def read_root():
    return {"status": "active", "service": "Intelligence Service (Python)"}


@app.get("/health")
async def health_check():
    status = "OPERATIONAL"
    dependencies = {}

    pool = getattr(app.state, "db_pool", None)
    if pool:
        try:
            async with pool.acquire() as conn:
                await conn.execute("SELECT 1")
                dependencies["database"] = "OPERATIONAL"
        except Exception:
            dependencies["database"] = "OFFLINE"
            status = "DEGRADED"
    else:
        dependencies["database"] = "DISABLED"
        status = "DEGRADED"

    from nlp_analyzer import analyzer
    if analyzer and analyzer.nlp:
        dependencies["nlp_model"] = "LOADED"
    else:
        dependencies["nlp_model"] = "ERROR"
        status = "DEGRADED"

    return {"status": status, "service": "intelligence-service", "dependencies": dependencies}


@app.get("/pipeline-status")
async def pipeline_status():
    """Measured state of the analysis pipeline (see pipeline_metrics.py)."""
    from nlp_analyzer import analyzer

    model = None
    if analyzer and analyzer.nlp is not None:
        meta = getattr(analyzer.nlp, "meta", {}) or {}
        model = f"{meta.get('lang', 'en')}_{meta.get('name', 'unknown')} {meta.get('version', '')}".strip()

    return metrics.snapshot(
        tier1_model=model,
        tier1_ready=model is not None,
        tier2_provider=LLM_PROVIDER if llm else None,
        tier2_model=LLM_MODEL if llm else None,
        tier2_enabled=llm is not None,
        persistence_enabled=getattr(app.state, "db_pool", None) is not None,
    )


@app.get("/metrics")
def prometheus_metrics():
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)


if __name__ == "__main__":
    uvicorn.run(app, host="0.0.0.0", port=8000)
