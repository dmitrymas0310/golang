#!/usr/bin/env python3
"""Exercise a running stand. Creates two isolated demo accounts and test data."""
import csv
import io
import json
import os
import secrets
import urllib.error
import urllib.request

base = os.environ.get('API_URL', 'http://localhost:8080').rstrip('/')
checks = 0


def request(path, status=200, token=None, data=None, media='application/json', method=None):
    global checks
    headers = {}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    if data is not None:
        headers['Content-Type'] = media
        data = (json.dumps(data, ensure_ascii=False).encode() if media == 'application/json' else data.encode())
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    try:
        response = urllib.request.urlopen(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        body = response.read().decode()
        assert response.status == status, (path, response.status, body)
        result = list(csv.reader(io.StringIO(body))) if response.headers.get_content_type() == 'text/csv' else json.loads(body)
    checks += 1
    print('PASS', status, path, flush=True)
    return result


request('/ping')
request('/ready')
assert request('/openapi.json')['openapi'] == '3.0.3'
protected = ['/api/budgets', '/api/transactions', '/api/reports/summary', '/api/reports/details',
             '/api/transactions/export.csv', '/api/transactions/import.csv', '/api/transactions/bulk']
for path in protected:
    request(path, 401)
request('/api/transactions', 401, token='bad.token.signature')
suffix = secrets.token_hex(6)
credentials = {'email': 'demo-' + suffix + '@example.com', 'password': secrets.token_urlsafe(18)}
token = request('/auth/register', 201, data=credentials)['access_token']
request('/auth/register', 409, data=credentials)
request('/auth/login', 401, data={**credentials, 'password': 'wrong-password'})
assert request('/auth/login', data=credentials)['token_type'] == 'Bearer'
request('/auth/register', 400, data={'email': 'bad', 'password': 'short'})
other = request('/auth/register', 201, data={'email': 'other-' + suffix + '@example.com', 'password': credentials['password']})['access_token']
request('/api/budgets', 201, token, {'category': 'еда', 'limit': 1000})
request('/api/budgets', 201, token, {'category': 'коммунальные', 'limit': 200})
request('/api/transactions', 201, token, {'amount': 450, 'category': 'еда', 'description': 'ланч, чай', 'date': '2026-11-02'})
bulk = request('/api/transactions/bulk?workers=4', token=token, data=[
    {'amount': 50, 'category': 'еда', 'date': '2026-11-03'},
    {'amount': 0, 'category': 'еда', 'date': '2026-11-03'},
    {'amount': 100, 'category': 'транспорт', 'date': '2026-11-03'}])
assert (bulk['accepted'], bulk['rejected'], bulk['errors'][0]['index']) == (2, 1, 1)
data = 'amount,category,description,date\n20,еда,кофе,2026-11-04\nbad,еда,,2026-11-04\n0,еда,,2026-11-04\n50,транспорт,автобус,2026-11-04\n'
result = request('/api/transactions/import.csv?workers=2', token=token, data=data, media='text/csv')
assert (result['accepted'], result['rejected']) == (2, 2)
assert [item['index'] for item in result['errors']] == [1, 2]
request('/api/transactions/import.csv', 400, token, 'wrong,headers\n', 'text/csv')
request('/api/transactions/import.csv?workers=0', 400, token, data, 'text/csv')
request('/api/transactions', 409, token, {'amount': 481, 'category': 'еда', 'date': '2026-11-05'})
assert len(request('/api/transactions', token=token)) == 5
assert len(request('/api/budgets', token=token)) == 2
period = '?from=2026-11-01&to=2026-11-30'
expected = {'еда': 520, 'транспорт': 150}
assert request('/api/reports/summary' + period, token=token) == expected
assert request('/api/reports/summary' + period, token=token) == expected
details = request('/api/reports/details' + period, token=token)
assert details['total'] == 670
categories = {row['category']: row for row in details['categories']}
assert categories['еда']['used_percent'] == 52
assert categories['коммунальные']['used_percent'] == 0
assert categories['транспорт']['limit'] is None
export = request('/api/transactions/export.csv', token=token)
assert export[0] == ['id', 'amount', 'category', 'description', 'date'] and len(export) == 6
assert any(row[3] == 'ланч, чай' for row in export[1:])
assert request('/api/transactions', token=other) == []
assert request('/api/budgets', token=other) == []
assert request('/api/reports/summary' + period, token=other) == {}
assert request('/api/transactions/export.csv', token=other) == [export[0]]
# A distinct budget in the same category must not conflict with the first user.
request('/api/budgets', 201, other, {'category': 'еда', 'limit': 10})
request('/api/transactions', 409, other, {'amount': 11, 'category': 'еда', 'date': '2026-11-05'})
assert request('/api/reports/summary' + period, token=token) == expected
request('/api/reports/summary?from=bad&to=2026-11-30', 400, token)
print('All', checks, 'HTTP checks passed; no tokens or passwords were printed.')
