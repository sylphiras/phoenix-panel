# Compatibility harness

Sends the same Application API requests to a real Pterodactyl panel and to
Phoenix, both pointed at the same database, and reports any difference in
status code, JSON body or key order.

```sh
python3 fake_wings.py 8099 &          # stands in for Wings
python3 compare.py http://127.0.0.1:8090 http://127.0.0.1:8091 "$PTLA_KEY" application.json
python3 compare.py http://127.0.0.1:8090 http://127.0.0.1:8091 "$PTLA_KEY" application-writes.json
```

`application.json` holds read and validation cases. `application-writes.json`
holds scenarios that create a location, node, allocations, a server and a
database (needs a row in `database_hosts`), change them and delete them
again, run once against each panel.

Cases marked `deviation` are intentional differences, such as requests that
make Pterodactyl answer with a 500.

## Wings remote API

`remote.json` covers `/api/remote`. Pass a node's `<token id>.<token>` as the
token. Steps can send a literal header with `"auth": "<header>"` (or none
with `"auth": null`). Clear Pterodactyl's cache and restart Phoenix first so
the SFTP login throttles start empty:

```sh
php artisan cache:clear   # in the Pterodactyl directory
COMPAT_TOKENS="admin=...,client=...,sub=...,other=..." \
  python3 compare.py http://127.0.0.1:8090 http://127.0.0.1:8091 "$NODE_TOKEN" remote.json
```

## Sign-in flows

The `auth_*.py` scripts drive `/auth` with a cookie jar and CSRF token and
print every response, so the output of both panels can be diffed:

```sh
python3 auth_probe.py http://127.0.0.1:8090 > ptero.txt
python3 auth_probe.py http://127.0.0.1:8091 > phoenix.txt
python3 auth_flows.py <base> 2fa|lockout|pages   # needs a "tfa" user, see the script
python3 auth_reset.py <base> <mail log file>     # MAIL_MAILER=log on both panels
```

The `/auth` routes are throttled at 10 requests a minute per IP, so wait a
minute between runs.
