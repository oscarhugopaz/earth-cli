# Examples

Three watches to try with the local runner:

```console
$ go build -o bin/earth ./cmd/earth
$ ./bin/earth watch run -f watch/examples/vineyard.yaml
$ ./bin/earth watch run -f watch/examples/rotterdam-flood.yaml
$ ./bin/earth watch run -f watch/examples/santiago-heat.yaml
```

`vineyard` uses Sentinel-2 NDVI and NDMI at 20 m. `rotterdam-flood` uses the
MNDWI flood observation. `santiago-heat` uses Sentinel-3 land surface
temperature at 1 km.

The local run needs the Copernicus credentials that `earth-cli` already uses.
The `plan.ndvi.json` file is a resolved-plan example for the hosted runtime.
