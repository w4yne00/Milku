"""Supervise the private Milku services, including on hosts without systemd."""
import hashlib
import hmac
import os
import signal
import socket
import subprocess as sp
import sys
import tempfile
import time
from pathlib import Path
from urllib.request import urlopen

BASE = Path("/opt/milku")
HOME = Path.home()
env = os.environ
notify = env.pop("NOTIFY_SOCKET", "")
common = {k: env[k] for k in ("PATH", "LD_LIBRARY_PATH", "HOME", "LANG", "OPENBLAS_NUM_THREADS")}
children = []
stopping = False


def stop(*_):
    global stopping
    stopping = True


def check():
    if stopping:
        sys.exit(0)
    for child in children:
        if child.poll() is not None:
            raise RuntimeError(f"{child.args[0]} exited with {child.returncode}")


def start(args, *, environ=common, cwd=HOME, config=None):
    check()
    child = sp.Popen(args, env=environ, cwd=cwd, stdin=sp.PIPE if config else sp.DEVNULL)
    children.append(child)
    if config:
        with child.stdin:
            child.stdin.write(config.encode())
    return child


def ready(stage, probe):
    end = time.monotonic() + 120
    while time.monotonic() < end:
        check()
        try:
            if probe():
                check()
                return
        except (OSError, sp.TimeoutExpired):
            pass
        time.sleep(0.5)
    raise RuntimeError(f"timeout waiting for {stage}")


def responds(args, *, auth=None, expected=None):
    result = sp.run(args, env=common | (auth or {}), timeout=3, capture_output=True)
    return result.returncode == 0 and (expected is None or result.stdout.strip() == expected)


def http_ok(url):
    with urlopen(url, timeout=2) as response:
        return response.status == 200


def config_error(message):
    print(f"Milku: {message}", file=sys.stderr)
    sys.exit(os.EX_CONFIG)


def database():
    data = HOME / "postgres"
    if not data.exists():
        if any((HOME / "files").iterdir()) or any((HOME / "redis").iterdir()):
            config_error("Missing PostgreSQL cluster with existing state. Restore from backup.")
        with tempfile.TemporaryDirectory(dir=HOME) as tmp:
            sp.run(["initdb", "-D", tmp, "-U", "postgres", "-A", "scram-sha-256",
                    "--pwfile=/dev/stdin", "--encoding=UTF8", "--locale=C.UTF-8"],
                   input=(env["DB_PASSWORD"] + "\n").encode(), check=True, env=common, timeout=60)
            Path(tmp).rename(data)
    if not (data / "PG_VERSION").is_file() or (data / "PG_VERSION").read_text().strip() != "17":
        config_error("Incomplete or incompatible PostgreSQL cluster. Restore from backup.")
    start(["postgres", "-D", data, "-h", "127.0.0.1", "-p", "15432", "-k", HOME / "tmp",
           "-c", "shared_preload_libraries=pg_search", "-c", "jit=off",
           "-c", "timezone=GMT", "-c", "log_timezone=GMT"])
    conn = ["-h", HOME / "tmp", "-p", "15432", "-U", "postgres"]
    ready("PostgreSQL", lambda: responds(["pg_isready", *conn, "-d", "postgres"]))
    admin = common | {"PGPASSWORD": env["DB_PASSWORD"]}

    def sql(query, db="WeKnora"):
        check()
        return sp.run(["psql", "-XqAt", "-v", "ON_ERROR_STOP=1", *conn, "-d", db],
                      env=admin, input=query, text=True, stdout=sp.PIPE, check=True, timeout=30).stdout.strip()

    # Use the app image's migrate binary. The app logs migration errors and can
    # continue serving, so complete and verify the schema before starting it.
    migrations = BASE / "app/migrations/versioned"
    latest = max(int(p.name.split("_")[0]) for p in migrations.glob("*.up.sql"))
    password = hmac.new(env["DB_PASSWORD"].encode(), b"milku_app", hashlib.sha256).hexdigest()
    try:
        sql("""SELECT 'CREATE DATABASE "WeKnora"' WHERE NOT EXISTS
               (SELECT FROM pg_database WHERE datname='WeKnora') \\gexec\n""", "postgres")
        migration = start([
            "migrate", "-path", migrations, "-database",
            "postgres://postgres@127.0.0.1:15432/WeKnora?sslmode=disable&options=-c%20app.skip_embedding=false",
            "up"], environ=admin)
        deadline = time.monotonic() + 300
        while migration.poll() is None:
            if stopping:
                sys.exit(0)  # shutdown() stops the migration before PostgreSQL.
            if time.monotonic() >= deadline:
                config_error("Database migration timed out. Check the cluster before restarting.")
            time.sleep(0.25)
        children.remove(migration)
        if migration.returncode:
            config_error("Database migration failed. Check the cluster before restarting.")
        if sql("SELECT version FROM schema_migrations WHERE NOT dirty") != str(latest):
            config_error("Unexpected migration version or dirty database")
        if sql("SELECT count(*) FROM pg_extension WHERE extname IN ('pg_search','pg_trgm','vector')") != "3":
            config_error("Missing PostgreSQL search extensions")
        # The retriever creates per-dimension HNSW indexes on embeddings.
        sql(f"""SELECT 'CREATE ROLE milku_app LOGIN' WHERE NOT EXISTS
                (SELECT FROM pg_roles WHERE rolname='milku_app') \\gexec
            ALTER ROLE milku_app NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '{password}';
            GRANT USAGE, CREATE ON SCHEMA public TO milku_app;
            GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO milku_app;
            REVOKE INSERT, UPDATE, DELETE ON schema_migrations FROM milku_app;
            GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO milku_app;
            GRANT UPDATE ON SEQUENCE public.chunks_seq_id_seq, public.knowledge_tags_seq_id_seq TO milku_app;
            ALTER TABLE public.embeddings OWNER TO milku_app;""")
    except (sp.CalledProcessError, sp.TimeoutExpired):
        config_error("Database migration or role setup failed. Check for dirty state and restore from backup.")
    env["DB_PASSWORD"] = password


def run():
    for port in (15432, 16379, 50051, 18080, 8080):
        with socket.socket() as sock:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            sock.bind(("127.0.0.1", port))
    database()
    start(["redis-server", "-"], config=f"""bind 127.0.0.1
port 16379
dir {HOME}/redis
appendonly yes
requirepass {env['REDIS_PASSWORD']}
""")
    ready("Redis", lambda: responds(["redis-cli", "-p", "16379", "ping"],
                                    auth={"REDISCLI_AUTH": env["REDIS_PASSWORD"]}, expected=b"PONG"))
    reader = {k: v for k, v in env.items() if k.startswith(("DOCREADER_", "SSRF_", "PLAYWRIGHT_"))
              or k in ("GRPC_AUTH_TOKEN", "JAVA_HOME", "SSL_CERT_FILE", "REQUESTS_CA_BUNDLE",
                       "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "PYTHONDONTWRITEBYTECODE",
                       "FONTCONFIG_FILE", "ANTIWORDHOME", "__EGL_VENDOR_LIBRARY_DIRS",
                       "LIBGL_DRIVERS_PATH", "LIBGL_ALWAYS_SOFTWARE", "GIO_EXTRA_MODULES")}
    start(["python3", "-m", "docreader.main"], cwd=BASE, environ=common | reader)
    ready("DocReader", lambda: responds(["grpc_health_probe", "-addr=" + env["DOCREADER_ADDR"]]))
    start(["./WeKnora"], cwd=BASE / "app", environ=env)
    ready("WeKnora", lambda: http_ok("http://127.0.0.1:18080/health"))
    conf = "nginx-https.conf" if env.get("FRONTEND_BASE_URL", "").startswith("https://") else "nginx.conf"
    start(["nginx", "-p", f"{HOME}/", "-c", BASE / "nginx" / conf, "-e", "stderr", "-g", "daemon off;"])
    ready("Nginx", lambda: http_ok("http://127.0.0.1:8080/"))
    if notify:
        with socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM) as sock:
            sock.sendto(b"READY=1", "\0" + notify[1:] if notify.startswith("@") else notify)
    while True:
        check()
        time.sleep(0.5)


def shutdown():
    # Drain the proxy and API while their dependencies are still available.
    for child in reversed(children):
        if child.poll() is not None:
            continue
        name = child.args[0]
        child.send_signal({"nginx": signal.SIGQUIT, "postgres": signal.SIGINT}.get(name, signal.SIGTERM))
        try:
            child.wait(timeout=30 if name in ("./WeKnora", "postgres") else 8)
        except sp.TimeoutExpired:
            print(f"Milku: timeout stopping {name}", file=sys.stderr)
            child.kill()
            child.wait()


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    try:
        run()
    except (OSError, RuntimeError, sp.SubprocessError) as exc:
        sys.exit(f"Milku: {exc}")
    finally:
        shutdown()
