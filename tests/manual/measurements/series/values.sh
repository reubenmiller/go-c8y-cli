#!/bin/bash
# Creates a device with one measurement of two series and lists its series.
# Arguments are added to the list command.
set -e
DEVICE=$(c8y devices create --name "series_$RANDOM$RANDOM" --select id --output csv </dev/null)
cleanup() { c8y devices delete --id "$DEVICE" </dev/null >/dev/null; }
trap cleanup EXIT

c8y measurements create --device "$DEVICE" --type c8y_Env --time "-10min" \
    --template "{c8y_Temperature: {T: {value: 20.5, unit: 'C'}}, c8y_Humidity: {H: {value: 50, unit: '%'}}}" </dev/null >/dev/null

if [ $# = 0 ]; then
    set -- --select series,unit,min,max --output csvheader
fi
c8y measurements series list --device "$DEVICE" --dateFrom -1h "$@" </dev/null
