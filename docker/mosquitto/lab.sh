#!/bin/sh
set -eu
umask 077
: "${MQTT_PASSWORD:?missing broker password}"
printf 'swiftlead:%s\n' "$MQTT_PASSWORD" > /tmp/lab.passwd
mosquitto_passwd -U /tmp/lab.passwd
printf '%s\n' 'listener 1883' 'allow_anonymous false' 'password_file /tmp/lab.passwd' 'log_dest stdout' 'persistence false' 'max_packet_size 16384' > /tmp/lab.conf
exec mosquitto -c /tmp/lab.conf
