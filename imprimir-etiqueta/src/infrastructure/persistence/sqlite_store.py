import json
import sqlite3
from contextlib import contextmanager
from datetime import datetime
from uuid import uuid4

from src.domain.entities.label import Label


class SQLiteStore:
    def __init__(self, path):
        self.path = str(path)
        with self.connection() as db:
            db.executescript('''
                PRAGMA journal_mode=WAL;
                CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
                CREATE TABLE IF NOT EXISTS jobs (
                    id TEXT PRIMARY KEY, label_uuid TEXT NOT NULL, requested_at TEXT NOT NULL,
                    printer TEXT NOT NULL, transport TEXT NOT NULL, mode TEXT NOT NULL,
                    status TEXT NOT NULL, message TEXT, spooler_id TEXT, artifact TEXT,
                    payload TEXT NOT NULL);
                CREATE INDEX IF NOT EXISTS jobs_date ON jobs(requested_at DESC);
            ''')
            db.execute("UPDATE jobs SET status='interrupted', message=? WHERE status='pending'",
                       ('Aplicação interrompida; envio pode ter ocorrido. Verifique a fila antes de reimprimir.',))

    @contextmanager
    def connection(self):
        db = sqlite3.connect(self.path, timeout=15)
        db.row_factory = sqlite3.Row
        try:
            with db:
                yield db
        finally:
            db.close()

    def setting(self, key, default=None):
        with self.connection() as db:
            row = db.execute('SELECT value FROM settings WHERE key=?', (key,)).fetchone()
        return json.loads(row['value']) if row else default

    def save_setting(self, key, value):
        with self.connection() as db:
            db.execute('INSERT OR REPLACE INTO settings VALUES (?,?)', (key, json.dumps(value, ensure_ascii=False)))

    def create_job(self, label: Label, printer, mode):
        request_id = str(uuid4())
        with self.connection() as db:
            db.execute('INSERT INTO jobs VALUES (?,?,?,?,?,?,?,?,?,?,?)',
                       (request_id, label.uuid, datetime.now().astimezone().isoformat(timespec='seconds'),
                        printer.name, printer.transport, mode, 'pending', '', None, None,
                        json.dumps(label.to_dict(), ensure_ascii=False)))
        return request_id

    def finish_job(self, request_id, status, message, job_id=None, artifact=None):
        with self.connection() as db:
            db.execute('UPDATE jobs SET status=?, message=?, spooler_id=?, artifact=? WHERE id=?',
                       (status, message, job_id, artifact, request_id))

    def history(self, status='', query='', limit=500):
        sql, args = 'SELECT * FROM jobs WHERE 1=1', []
        if status:
            sql += ' AND status=?'
            args.append(status)
        if query:
            sql += ' AND (label_uuid LIKE ? OR requested_at LIKE ? OR printer LIKE ?)'
            args.extend([f'%{query}%'] * 3)
        with self.connection() as db:
            return [dict(row) for row in db.execute(sql + ' ORDER BY requested_at DESC, rowid DESC LIMIT ?', (*args, limit))]

    def label_for_job(self, request_id):
        with self.connection() as db:
            row = db.execute('SELECT payload FROM jobs WHERE id=?', (request_id,)).fetchone()
        if not row:
            raise ValueError('Solicitação não encontrada.')
        return Label(**json.loads(row['payload']))

    def stats(self):
        with self.connection() as db:
            row = db.execute("SELECT count(*) AS total, coalesce(sum(status='failed'),0) AS errors, max(requested_at) AS last FROM jobs").fetchone()
        return dict(row)
