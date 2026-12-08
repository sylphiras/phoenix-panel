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
