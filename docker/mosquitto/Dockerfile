FROM eclipse-mosquitto:2.0.22
COPY --chmod=755 docker/mosquitto/lab.sh /usr/local/bin/lab-broker
USER mosquitto
ENTRYPOINT ["/usr/local/bin/lab-broker"]
