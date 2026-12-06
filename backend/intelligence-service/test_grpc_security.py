import grpc_server


def test_production_environment_requires_mutual_tls(monkeypatch):
    monkeypatch.setenv("ENV", "production")
    monkeypatch.delenv("NODE_ENV", raising=False)
    assert grpc_server.is_production_environment()


def test_development_environment_is_not_production(monkeypatch):
    monkeypatch.setenv("ENV", "development")
    monkeypatch.delenv("NODE_ENV", raising=False)
    assert not grpc_server.is_production_environment()
