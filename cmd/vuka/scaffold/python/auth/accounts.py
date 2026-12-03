"""Accounts: the users table, their passwords, and signing visitors in and out.

pages/register.vuka.html makes an account; the sign-in form on
pages/login.vuka.html posts to /login below. Signing in and out set the
session's cookie, so they happen in endpoints (HTTP responses), not in a
live page's events. The engine keeps the sign-in and hands every call the
user load() returns: ctx.user.
"""

import hashlib
import hmac
import json
import os
from dataclasses import dataclass, field
from urllib.parse import parse_qs, unquote, urlencode, urlsplit

import vuka
from vuka.db import Database


@dataclass
class User:
    """A user as handlers read it: ctx.user."""

    id: str
    email: str
    name: str
    perms: list[str] = field(default_factory=list)


# scrypt's cost: 16 MiB of memory per hash, so a guessed password costs.
SCRYPT = {"n": 2**14, "r": 8, "p": 1}


def hash_password(password: str) -> str:
    """The password as stored: a random salt and scrypt's key, in hex, joined by $."""
    salt = os.urandom(16)
    key = hashlib.scrypt(password.encode(), salt=salt, **SCRYPT)
    return salt.hex() + "$" + key.hex()


def check_password(password: str, encoded: str) -> bool:
    """Whether password is the one encoded was made from."""
    salt, _, key = encoded.partition("$")
    try:
        got = hashlib.scrypt(password.encode(), salt=bytes.fromhex(salt), **SCRYPT)
    except ValueError:
        return False
    return hmac.compare_digest(got.hex(), key)


class Users:
    """The users table (migrations/versions/0001_create_users.py). Emails are
    kept lower-cased, so one address is one account."""

    def __init__(self, database: Database):
        self.database = database

    def get(self, id: str) -> User | None:
        if not id.isdigit():
            return None
        with self.database.transaction() as db:
            row = db.fetchone(f"select id, email, name, perms from users where id = {db.placeholder}", (int(id),))
        return _user(row) if row else None

    def find(self, email: str) -> tuple[User, str] | None:
        """The user registered with email, and its password's hash."""
        with self.database.transaction() as db:
            row = db.fetchone(
                f"select id, email, name, perms, password_hash from users where email = {db.placeholder}",
                (email.strip().lower(),),
            )
        return (_user(row), row["password_hash"]) if row else None

    def create(self, name: str, email: str, password: str) -> User:
        email = email.strip().lower()
        with self.database.transaction() as db:
            p = db.placeholder
            db.execute(
                f"insert into users (email, name, password_hash, perms) values ({p}, {p}, {p}, {p})",
                (email, name, hash_password(password), "[]"),
            )
            row = db.fetchone(f"select id, email, name, perms from users where email = {p}", (email,))
        return _user(row)


def _user(row: dict) -> User:
    return User(str(row["id"]), row["email"], row["name"], json.loads(row["perms"] or "[]"))


_users: Users | None = None


@vuka.provide(eager=True)
def users_table(database: Database) -> Users:
    global _users
    _users = Users(database)
    return _users


def table() -> Users:
    """The users table for the endpoints below, which take no services yet."""
    if _users is None:
        raise RuntimeError("accounts: the app isn't running")
    return _users


@vuka.users
def load(id: str, users: Users) -> User | None:
    """The signed-in visitor's user, by the id vuka.sign_in was given."""
    return users.get(id)


def see(to: str) -> vuka.Response:
    return vuka.Response(303, headers={"Location": to})


def form_of(body) -> dict[str, str]:
    """A posted form's fields: url-encoded from a browser, or JSON from a script."""
    if isinstance(body, dict):
        return {k: str(v) for k, v in body.items()}
    return {k: v[0] for k, v in parse_qs(body or "").items()}


def safe_next(url: str) -> str:
    """Where a sign-in goes on to: a path of this app, else the account page.

    One leading slash, no control character or backslash anywhere, decoded
    or not: browsers drop or reinterpret those, which could lead elsewhere.
    """
    path = unquote(urlsplit(url).path)
    if (
        len(url) > 2048
        or not url.startswith("/")
        or url.startswith("//")
        or path.startswith("//")
        or any(c < " " or c in "\x7f\\" for c in url + path)
    ):
        return "/account"
    return url


def back_to_login(error: str, email: str, then: str) -> vuka.Response:
    query = {"error": error, "email": email} | ({"next": then} if then else {})
    return see("/login?" + urlencode(query))


@vuka.post("/login")
def login(body=None):
    form = form_of(body)
    email, then = form.get("email", "").strip().lower(), form.get("next", "")
    found = table().find(email)
    uid = found[0].id if found else None
    if vuka.login_wait(email, uid) is not None:
        return back_to_login("throttled", email, then)
    if found is None or not check_password(form.get("password", ""), found[1]):
        vuka.login_failed(email, uid)  # counted: enough of them lock the login a while
        return back_to_login("invalid", email, then)
    vuka.sign_in(uid, login=email)
    return see(safe_next(then))


@vuka.post("/logout")
def logout():
    vuka.sign_out()
    return see("/")
