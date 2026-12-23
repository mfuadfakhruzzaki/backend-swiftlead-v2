"""Functional test for the disposable Compose overlay only, never real devices."""
import json
import os
from pathlib import Path
from queue import Queue, Empty
import secrets
import threading
import time

import paho.mqtt.client as mqtt
import requests
from websockets.sync.client import connect


BASE = 'http://127.0.0.1:41808'
API = BASE + '/api/v1'
FIXTURE = Path(__file__).resolve().parents[1] / 'internal/mqtt/testdata/gateway.json'


def run():
    if os.environ.get('SIMULATION') != 'isolated-compose':
        raise RuntimeError('Use only the fresh disposable compose test project')
    session = requests.Session()
    session.trust_env = False
    assert session.get(BASE + '/health', timeout=5).text == 'OK'
    assert session.get(BASE + '/ready', timeout=5).json() == {'status': 'ready'}

    def call(method, path, data=None, expected=200):
        res = session.request(method, API + path, json=data, timeout=10, allow_redirects=False)
        if res.status_code != expected:
            raise AssertionError((method, path, res.status_code, expected))
        if expected < 300:
            return res.json().get('data')

    call('GET', '/users/me', expected=401)
    call('POST', '/auth/register', {}, 400)
    account = {'email': f'sim-{secrets.token_hex(6)}@example.invalid',
               'password': secrets.token_hex(16) + 'Az9!'}
    call('POST', '/auth/register', {**account, 'name': 'Simulator'}, 201)
    token = call('POST', '/auth/login', account)['token']
    session.headers['Authorization'] = 'Bearer ' + token
    assert call('GET', '/users/me')['email'] == account['email']
    site = call('POST', '/rbw', {'code': secrets.token_hex(6), 'name': 'Simulation', 'total_floors': 1}, 201)['id']
    assert call('GET', '/rbw/' + site)['name'] == 'Simulation'
    print('health OK, ready, private 401, invalid 400, login and RBW create/read OK', flush=True)
    fixture = json.loads(FIXTURE.read_text())
    node_path = '/rbw/' + site + '/nodes'
    sensor_node = call('POST', node_path, {'node_type': 'nest', 'node_code': 'sim-nest',
                       'esp32_uid': fixture['esp32_uid']}, 201)['id']
    pump = call('POST', node_path, {'node_type': 'pump', 'node_code': 'sim-pump',
                'has_pump': True, 'esp32_uid': '02:00:00:00:00:02'}, 201)
    assert pump['pump_auto_mode'] is True
    endpoint = '/nodes/' + pump['id'] + '/pump'
    sensor = call('POST', '/nodes/' + sensor_node + '/sensors', {'sensor_type': 'temp', 'unit': '°C'}, 201)['id']
    call('PATCH', endpoint + '/mode', {}, 400)
    on = {'action': 'sprayer_set', 'value': 1}
    off = {**on, 'value': 0}
    call('PATCH', endpoint, on, 409)
    call('PATCH', endpoint + '/mode', {'auto_mode': False})
    commands = Queue()
    subscribed = threading.Event()
    client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id='gateway-test-subscriber')
    client.username_pw_set('swiftlead', os.environ['SERVICE_PASSWORD_64_MQTT'])
    client.on_message = lambda _, __, msg: commands.put((msg.topic, json.loads(msg.payload)))
    client.on_subscribe = lambda *_: subscribed.set()
    client.connect('127.0.0.1', 41883)
    client.loop_start()
    client.subscribe('swiftlead/cmd/#', qos=1)
    assert subscribed.wait(5)
    topic = 'swiftlead/tel/' + fixture['esp32_uid']
    control = 'swiftlead/cmd/pump/set'

    try:
        with connect('ws://127.0.0.1:41808/api/v1/ws', additional_headers=session.headers,
                     proxy=None, open_timeout=5) as ws:
            def send(seq):
                data = {**fixture, 'timestamp': int(time.time()), 'seq': seq}
                client.publish(topic, json.dumps(data), qos=1).wait_for_publish(5)
                events = {}
                deadline = time.monotonic() + 12
                while not {'sensor_reading', 'ai_decision'} <= events.keys():
                    for line in ws.recv(timeout=max(0.1, deadline - time.monotonic())).splitlines():
                        event = json.loads(line)
                        events[event['type']] = event['data']
                reading = events['sensor_reading']
                assert reading['sensor_id'] == sensor and reading['value'] == fixture['temp']
                assert events['ai_decision']['sprayer_on'] is True
                assert events['ai_decision']['sprayer_reason'] == 'local-stub'

            send(123)
            rows = call('GET', '/sensors/' + sensor + '/readings')
            assert len(rows) == 1 and rows[0]['value'] == 28.5
            try:
                commands.get(timeout=2)
                raise AssertionError('AI published in manual mode')
            except Empty:
                pass
            print('MQTT → TimescaleDB → API 28.5 °C + WS sensor_reading + AI stub, manual blocked AI', flush=True)
            for command in (on, off):
                call('PATCH', endpoint, command)
                assert commands.get(timeout=5) == (control, command)
            call('PATCH', endpoint + '/mode', {'auto_mode': True})
            send(124)
            assert commands.get(timeout=5) == (control, on)
            call('PATCH', endpoint + '/mode', {'auto_mode': False})
            call('PATCH', endpoint, off)
            assert commands.get(timeout=5) == (control, off)
            print('manual ON/OFF, AI ON, manual OFF received on exact isolated topic', flush=True)
    finally:
        client.disconnect()
        client.loop_stop()
    call('DELETE', '/rbw/' + site)


if __name__ == '__main__':
    run()
