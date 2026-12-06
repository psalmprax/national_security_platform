import grpc
import logging
import sys
import os
import asyncio

# Add the backend directory to sys.path to import generated stubs
sys.path.append(os.path.join(os.path.dirname(__file__), 'backend'))

import national_security_pb2
import national_security_pb2_grpc
from nlp_analyzer import analyze_alert_description
from pipeline_metrics import metrics

logger = logging.getLogger("intelligence-service-grpc")


def is_production_environment():
    return (os.getenv("ENV", "").strip().lower() == "production" or
            os.getenv("NODE_ENV", "").strip().lower() == "production")

class IntelligenceServiceServicer(national_security_pb2_grpc.IntelligenceServiceServicer):
    """Analyses alerts sent by core-api.

    core-api sends the plaintext report over this (mTLS) channel; it is never
    published to NATS or stored unencrypted. Results are written back to the
    alert together with analysed_at, which the dashboard uses to show the
    analysis backlog and latency.
    """

    def __init__(self, db_pool=None, on_analysed=None):
        self.db_pool = db_pool
        # Optional coroutine function(alert_id, content, analysis) for Tier 2 review.
        self.on_analysed = on_analysed

    async def _persist(self, alert_id, severity, risk_keywords):
        if not self.db_pool:
            metrics.skip("persist")
            return
        started = metrics.start()
        try:
            async with self.db_pool.acquire() as conn:
                await conn.execute(
                    "UPDATE alerts SET severity_score = $1, risk_keywords = $2, analysed_at = now() WHERE id = $3",
                    severity, risk_keywords, alert_id
                )
            metrics.finish("persist", started)
        except Exception as e:
            metrics.finish("persist", started, ok=False, error=str(e))
            logger.error(f"❌ Failed to persist analysis for {alert_id}: {e}")

    async def AnalyzeAlert(self, request, context):
        logger.info(f"Received gRPC AnalyzeAlert request for ID: {request.alert_id}")

        content = request.content_text
        if not content:
            # Nothing to analyse (e.g. a silent duress alert). Record that it was seen.
            metrics.skip("tier1")
            await self._persist(request.alert_id, None, [])
            return national_security_pb2.AnalyzeResponse(
                alert_id=request.alert_id,
                severity_score=0.0,
                risk_keywords=[],
                english_translation="",
                category="general"
            )

        started = metrics.start()
        try:
            analysis = analyze_alert_description(content)
        except Exception as e:
            metrics.finish("tier1", started, ok=False, error=str(e))
            logger.error(f"Tier 1 analysis failed for {request.alert_id}: {e}")
            await context.abort(grpc.StatusCode.INTERNAL, "analysis failed")
            return
        metrics.finish("tier1", started)

        severity = 0.2
        urgency_map = {'critical': 0.95, 'high': 0.75, 'medium': 0.5, 'low': 0.2}
        if 'urgency_level' in analysis:
            severity = urgency_map.get(analysis['urgency_level'], 0.2)

        # Flatten entities into prefixed risk_keywords
        risk_keywords = list(analysis.get('keywords', []))
        entities = analysis.get('entities', {})

        for person in entities.get('people', []):
            risk_keywords.append(f"PERSON:{person}")
        for location in entities.get('locations', []):
            risk_keywords.append(f"LOC:{location}")
        for vehicle in entities.get('vehicles', []):
            risk_keywords.append(f"VEHICLE:{vehicle}")
        for weapon in entities.get('weapons', []):
            risk_keywords.append(f"WEAPON:{weapon}")
        for org in entities.get('organizations', []):
            risk_keywords.append(f"ORG:{org}")

        response = national_security_pb2.AnalyzeResponse(
            alert_id=request.alert_id,
            severity_score=severity,
            risk_keywords=risk_keywords,
            english_translation=request.content_text,
            category=analysis.get('urgency_level', 'general')
        )
        if severity > 0.7:
            response.category = "emergency"

        await self._persist(request.alert_id, severity, risk_keywords)

        if self.on_analysed:
            asyncio.create_task(self.on_analysed(request.alert_id, content, analysis))
        else:
            metrics.skip("tier2")

        return response

async def serve(db_pool=None, on_analysed=None):
    server = grpc.aio.server()
    national_security_pb2_grpc.add_IntelligenceServiceServicer_to_server(
        IntelligenceServiceServicer(db_pool=db_pool, on_analysed=on_analysed), server
    )
    port = os.getenv("GRPC_PORT", "50051")
    
    ca_cert_file = os.getenv("GRPC_CA_CERT")
    server_cert_file = os.getenv("GRPC_SERVER_CERT")
    server_key_file = os.getenv("GRPC_SERVER_KEY")

    if ca_cert_file and server_cert_file and server_key_file:
        try:
            with open(ca_cert_file, 'rb') as f:
                root_certificates = f.read()
            with open(server_key_file, 'rb') as f:
                private_key = f.read()
            with open(server_cert_file, 'rb') as f:
                certificate_chain = f.read()

            server_credentials = grpc.ssl_server_credentials(
                [(private_key, certificate_chain)],
                root_certificates=root_certificates,
                require_client_auth=True
            )
            server.add_secure_port(f'[::]:{port}', server_credentials)
            logger.info(f"📡 gRPC Server started on port {port} (mTLS ENABLED)")
        except Exception as e:
            logger.error(f"❌ Failed to start gRPC server with mTLS: {e}")
            sys.exit(1)
    else:
        if is_production_environment():
            logger.critical("mTLS certificates are required in production; refusing insecure gRPC startup")
            raise RuntimeError("mTLS is required in production")
        server.add_insecure_port(f'[::]:{port}')
        logger.warning(f"gRPC Server started on port {port} without TLS (development only)")

    await server.start()
    return server
