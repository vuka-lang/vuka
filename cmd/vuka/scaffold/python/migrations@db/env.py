"""Alembic's environment: the database is DB_URL, else vuka.toml's [db] url."""

import os
import tomllib
from logging.config import fileConfig
from pathlib import Path

from alembic import context
from sqlalchemy import create_engine, pool

ROOT = Path(__file__).resolve().parent.parent

if context.config.config_file_name is not None:
    fileConfig(context.config.config_file_name)

# The models' MetaData, for alembic revision --autogenerate; None writes
# empty revisions to fill in by hand.
target_metadata = None

# SQLAlchemy names the driver in the URL's scheme: the ones vuka's extras install.
DRIVERS = {"postgres": "postgresql+psycopg", "postgresql": "postgresql+psycopg", "mysql": "mysql+pymysql"}


def database_url() -> str:
    url = os.environ.get("DB_URL")
    if not url:
        with open(ROOT / "vuka.toml", "rb") as f:
            url = tomllib.load(f).get("db", {}).get("url")
    if not url:
        raise SystemExit("migrations: no database: set [db] url in vuka.toml, or DB_URL")
    scheme, sep, rest = url.partition("://")
    return DRIVERS.get(scheme, scheme) + sep + rest


def run_offline() -> None:
    context.configure(url=database_url(), target_metadata=target_metadata, literal_binds=True)
    with context.begin_transaction():
        context.run_migrations()


def run_online() -> None:
    engine = create_engine(database_url(), poolclass=pool.NullPool)
    with engine.connect() as connection:
        context.configure(connection=connection, target_metadata=target_metadata)
        with context.begin_transaction():
            context.run_migrations()


if context.is_offline_mode():
    run_offline()
else:
    run_online()
