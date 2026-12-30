#!/usr/bin/env python3
"""Retest QA1215A BUG-01 / BUG-02 on starai-test via real HTTP entries."""
from __future__ import annotations

import json
import random
import threading
import time
import urllib.error
import urllib.request
from typing import Any

import paramiko

BASE = "https://starai-test.tenserpay.xyz"
ADMIN = f"{BASE}/admin/api"
API = f"{BASE}/api"
PWD = "BugFix@2026"
ADMIN_EMAIL = "admin@starai.local"
ADMIN_PWD = "admin@2026"
TAG = f"BF{time.strftime('%m%d%H%M%S')}{random.randint(10, 99)}"
RESULTS: list[dict[str, Any]] = []


def http(method: str, url: str, body: dict | None = None, token: str | None = None) -> tuple[int, Any]:
    data = None if body is None else json.dumps(body).encode()
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw = resp.read().decode()
            return resp.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as e:
        raw = e.read().decode(errors="replace")
        try:
            payload = json.loads(raw) if raw else {"message": raw}
        except json.JSONDecodeError:
            payload = {"message": raw}
        return e.code, payload


def ok(status: int, data: Any, what: str) -> Any:
    if status not in (200, 201) or not isinstance(data, dict) or data.get("code") != 0:
        raise RuntimeError(f"{what}: HTTP {status} {data}")
    return data.get("data")


def record(name: str, passed: bool, detail: Any):
    RESULTS.append({"name": name, "pass": passed, "detail": detail})
    print(f"[{'PASS' if passed else 'FAIL'}] {name}: {json.dumps(detail, ensure_ascii=False)[:600]}")


def ssh_connect():
    ssh = paramiko.SSHClient()
    ssh.set_missing_host_key_policy(paramiko.AutoAddPolicy())
    ssh.connect("10.129.35.62", username="root", password="ts@wsxdr5tgb", timeout=20, allow_agent=False, look_for_keys=False)
    return ssh


def sql(query: str) -> str:
    ssh = ssh_connect()
    try:
        with ssh.open_sftp() as sftp:
            with sftp.open("/tmp/bf.sql", "w") as f:
                f.write(query)
        cmd = r"""
set -a
. /data/starai-platform/.env.production
set +a
docker exec -i -e PGPASSWORD="$POSTGRES_PASSWORD" starai-postgres-1 \
  psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -f - < /tmp/bf.sql
"""
        _, out, err = ssh.exec_command(cmd)
        o = out.read().decode(errors="replace")
        e = err.read().decode(errors="replace")
        code = out.channel.recv_exit_status()
        if code != 0:
            raise RuntimeError(f"sql failed: {e or o}\n{query}")
        return o
    finally:
        ssh.close()


def sql_json(query: str) -> Any:
    out = sql(query)
    for ln in out.splitlines():
        ln = ln.strip()
        if ln.startswith("{") or ln.startswith("["):
            return json.loads(ln)
    raise RuntimeError(f"no json in: {out}")


def captcha() -> tuple[str, str]:
    _, cap = http("GET", f"{API}/auth/captcha")
    cid = ok(200, cap, "captcha")["id"]
    ssh = ssh_connect()
    try:
        ssh.exec_command(
            "for k in $(docker exec starai-redis-1 redis-cli --scan --pattern 'rate:*'); "
            "do docker exec starai-redis-1 redis-cli DEL \"$k\" >/dev/null; done"
        )
        _, o, _ = ssh.exec_command(f"docker exec starai-redis-1 redis-cli GET 'captcha:{cid}'")
        ans = o.read().decode().strip()
    finally:
        ssh.close()
    if not ans:
        raise RuntimeError("empty captcha")
    return cid, ans


def user_login(email: str, password: str) -> str:
    cid, ans = captcha()
    st, data = http("POST", f"{API}/auth/login/password", {
        "email": email, "password": password, "captcha_id": cid, "captcha_code": ans,
    })
    return ok(st, data, f"login {email}")["token"]


def admin_login() -> str:
    st, data = http("POST", f"{ADMIN}/login", {"email": ADMIN_EMAIL, "password": ADMIN_PWD})
    return ok(st, data, "admin login")["token"]


def register(email: str, password: str, nickname: str, referral: str = "") -> dict:
    body = {"email": email, "password": password, "nickname": nickname}
    if referral:
        body["referral_code"] = referral
    st, data = http("POST", f"{API}/auth/register", body)
    return ok(st, data, f"register {email}")


def mock_pay(token: str, package_id: str = "pay_100") -> str:
    st, data = http("POST", f"{API}/payment/orders", {"package_id": package_id, "channel": "mock"}, token=token)
    return ok(st, data, "mock pay")["order_no"]


def set_settings(admin: str, day: int, approval: bool, rate: float = 30):
    st, data = http("PUT", f"{ADMIN}/partner-settings", {
        "default_rate_percent": rate, "settlement_day": day, "statement_requires_approval": approval,
    }, token=admin)
    ok(st, data, "settings")


def get_settings(admin: str) -> dict:
    st, data = http("GET", f"{ADMIN}/partner-settings", token=admin)
    return ok(st, data, "get settings")


def run_settle(admin: str) -> int:
    st, data = http("POST", f"{ADMIN}/partner-statements/run", {}, token=admin)
    return int(ok(st, data, "run settle")["created"])


def refund(admin: str, order_no: str, amount: float, note: str) -> dict:
    st, data = http("POST", f"{ADMIN}/partner-refunds", {
        "order_no": order_no, "amount": amount, "note": note,
    }, token=admin)
    return ok(st, data, "refund")


def stop_partner(admin: str, public_id: str, stop_type: str):
    st, data = http("POST", f"{ADMIN}/partners/{public_id}/stop", {"stop_type": stop_type}, token=admin)
    ok(st, data, f"stop {stop_type}")


def create_partner(admin: str, email: str, name: str, rate: float = 30) -> dict:
    st, data = http("POST", f"{ADMIN}/partners", {
        "account": email, "name": name, "rate_percent": rate,
    }, token=admin)
    return ok(st, data, "create partner")


def create_sub(token: str, name: str, rate: float) -> dict:
    st, data = http("POST", f"{API}/partner/subs", {"name": name, "rate_percent": rate}, token=token)
    return ok(st, data, "create sub")


def invite_sub(token: str, sub_public_id: str) -> str:
    st, data = http("POST", f"{API}/partner/subs/{sub_public_id}/invite", {}, token=token)
    return ok(st, data, "invite")["token"]


def accept_invite(token: str, invite_token: str):
    st, data = http("POST", f"{API}/partner/invites/accept", {"token": invite_token}, token=token)
    ok(st, data, "accept invite")


def create_code(token: str, label: str = "bf") -> str:
    st, data = http("POST", f"{API}/partner/codes", {"label": label}, token=token)
    return ok(st, data, "create code")["code"]


def mul_div_round(a: int, b: int, c: int) -> int:
    if c == 0:
        return 0
    return (a * b + c // 2) // c


def commission_before(partner_public_id: str, order_no: str) -> dict:
    return sql_json(f"""
SELECT json_build_object(
  'amount_cents', ROUND(c.amount*100)::bigint,
  'order_cents', ROUND(o.amount*100)::bigint
) FROM partner_commissions c
JOIN partners p ON p.id=c.partner_id
JOIN orders o ON o.order_no=c.order_no
WHERE p.public_id='{partner_public_id}' AND c.order_no='{order_no}';
""")


def economic(partner_public_id: str, order_no: str) -> dict:
    q = f"""
SELECT json_build_object(
  'balance_cents', COALESCE((SELECT ROUND(balance*100)::bigint FROM partner_balances b
      JOIN partners p ON p.id=b.partner_id WHERE p.public_id='{partner_public_id}'),0),
  'pending_net_cents', COALESCE((SELECT ROUND(SUM(c.amount - c.refunded_amount)*100)::bigint
      FROM partner_commissions c JOIN partners p ON p.id=c.partner_id
      WHERE p.public_id='{partner_public_id}' AND c.order_no='{order_no}' AND c.status='pending'),0),
  'clawback_open_cents', COALESCE((SELECT ROUND(SUM(a.amount)*100)::bigint
      FROM partner_adjustments a JOIN partners p ON p.id=a.partner_id
      WHERE p.public_id='{partner_public_id}' AND a.order_no='{order_no}'
        AND a.kind='clawback' AND a.statement_id IS NULL),0),
  'partner_status', (SELECT status FROM partners WHERE public_id='{partner_public_id}'),
  'stop_type', (SELECT stop_type FROM partners WHERE public_id='{partner_public_id}'),
  'pending_count', (SELECT count(*) FROM partner_commissions c JOIN partners p ON p.id=c.partner_id
      WHERE p.public_id='{partner_public_id}' AND c.status='pending')
);
"""
    return sql_json(q)


def main() -> int:
    print(f"TAG={TAG}")
    admin = admin_login()
    old = get_settings(admin)
    print("settings before", old)
    try:
        set_settings(admin, day=15, approval=False, rate=30)

        # ---- BUG-01 ----
        bug01_ok = True
        details = []
        for i in range(3):
            email = f"bf01.l1.{TAG}.{i}@test.local".lower()
            register(email, PWD, f"BF01-{i}")
            p = create_partner(admin, email, f"BF01 L1 {TAG}-{i}", 30)
            tok = user_login(email, PWD)
            code = create_code(tok)
            uemail = f"bf01.u.{TAG}.{i}@test.local".lower()
            register(uemail, PWD, f"BF01U-{i}", referral=code)
            utok = user_login(uemail, PWD)
            order = mock_pay(utok, "pay_100")
            sql(
                f"UPDATE partner_commissions SET earned_at='2026-11-15 12:00:00+00' "
                f"WHERE order_no='{order}';"
            )
            before = commission_before(p["public_id"], order)
            amount_c = int(before["amount_cents"])
            order_c = int(before["order_cents"])
            refund_cents = 4000
            expected = amount_c - mul_div_round(amount_c, refund_cents, order_c)
            err1: list[str] = []
            err2: list[str] = []

            def do_refund(ono=order, idx=i):
                try:
                    refund(admin, ono, 40, f"bug01-{idx}")
                except Exception as e:  # noqa: BLE001
                    err1.append(str(e))

            def do_settle():
                try:
                    run_settle(admin)
                except Exception as e:  # noqa: BLE001
                    err2.append(str(e))

            th1 = threading.Thread(target=do_refund)
            th2 = threading.Thread(target=do_settle)
            th1.start()
            th2.start()
            th1.join()
            th2.join()
            snap = economic(p["public_id"], order)
            eco = int(snap["balance_cents"]) + int(snap["clawback_open_cents"]) + int(snap["pending_net_cents"])
            item = {
                "i": i, "order": order, "partner": p["public_id"], "expected": expected,
                "economic_cents": eco, "before": before, "snap": snap,
                "refund_err": err1, "settle_err": err2,
            }
            details.append(item)
            if eco != expected or err1 or err2:
                bug01_ok = False
        record("BUG-01 concurrent refund+settle keeps post-refund net", bug01_ok, details)

        # ---- BUG-02 ----
        email1 = f"bf02.l1.{TAG}@test.local".lower()
        email2 = f"bf02.l2.{TAG}@test.local".lower()
        register(email1, PWD, "BF02L1")
        register(email2, PWD, "BF02L2")
        p1 = create_partner(admin, email1, f"BF02 L1 {TAG}", 30)
        tok1 = user_login(email1, PWD)
        sub = create_sub(tok1, f"BF02 L2 {TAG}", 15)
        invite_token = invite_sub(tok1, sub["public_id"])
        tok2 = user_login(email2, PWD)
        accept_invite(tok2, invite_token)
        tok2 = user_login(email2, PWD)
        code2 = create_code(tok2, "bf02")
        uemail = f"bf02.u.{TAG}@test.local".lower()
        register(uemail, PWD, "BF02U", referral=code2)
        utok = user_login(uemail, PWD)
        order2 = mock_pay(utok, "pay_100")
        sql(
            f"UPDATE partner_commissions SET earned_at='2026-11-15 12:00:00+00' "
            f"WHERE order_no='{order2}';"
        )
        stop_partner(admin, sub["public_id"], "normal")
        stop_partner(admin, p1["public_id"], "violation")
        snap2 = economic(sub["public_id"], order2)
        run_settle(admin)
        snap2b = economic(sub["public_id"], order2)
        st, bal = http("GET", f"{API}/partner/balance", token=tok2)
        bal_d = ok(st, bal, "l2 balance")
        frozen = bool(bal_d.get("frozen"))
        bug02_ok = (
            snap2.get("stop_type") == "violation"
            and int(snap2.get("pending_count") or 0) == 0
            and int(snap2b.get("balance_cents") or 0) == 0
            and frozen
        )
        record("BUG-02 L1 violation upgrades normal-stopped L2", bug02_ok, {
            "l1": p1["public_id"], "l2": sub["public_id"], "order": order2,
            "before_settle": snap2, "after_settle": snap2b, "frozen": frozen, "balance_api": bal_d,
        })
    finally:
        try:
            set_settings(
                admin,
                day=int(old.get("settlement_day") or 15),
                approval=bool(old.get("statement_requires_approval")),
                rate=float(old.get("default_rate_percent") or 30),
            )
            print("settings restored", get_settings(admin))
        except Exception as e:  # noqa: BLE001
            print("settings restore failed", e)

    failed = [r for r in RESULTS if not r["pass"]]
    print(json.dumps({"tag": TAG, "failed": len(failed), "results": RESULTS}, ensure_ascii=False, indent=2))
    path = rf"D:\aiProject\starai\docs\docs\acceptance-evidence\retest-bug01-bug02-{TAG}.json"
    with open(path, "w", encoding="utf-8") as f:
        json.dump({"tag": TAG, "results": RESULTS}, f, ensure_ascii=False, indent=2)
    print("wrote", path)
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
