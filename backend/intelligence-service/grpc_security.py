import os


def is_production_environment():
    """Return whether this process is running with production settings."""
    return (
        os.getenv("ENV", "").strip().lower() == "production"
        or os.getenv("NODE_ENV", "").strip().lower() == "production"
    )
