"""device_matrix.py: the compatibility matrix is generated from contract/devices.yaml (never written by hand), and --check fails if it
is stale or if a guide anchor the catalog points to does not exist, in English or in Spanish. With a fake catalog in a temporary root."""
import os, subprocess, sys, tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
TOOL = os.path.join(HERE, '..', 'device_matrix.py')
failures = 0


def check(name, cond, detail=''):
    global failures
    print(('  ✓ ' if cond else '  ✗ ') + name + ('' if cond else f': {detail}'))
    failures += 0 if cond else 1


def run(root, *args):
    return subprocess.run([sys.executable, '-I', TOOL, '--root', root, *args], capture_output=True, text=True)


def write(root, path, text):
    p = os.path.join(root, path)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, 'w', encoding='utf-8') as f:
        f.write(text)


CATALOG = '''version: 0.2.0
levels: [hardware, vendor_software, recorded, community]
upcoming: [openwrt]
devices:
  acme_switch:
    brand: "Acme"
    family: "Managed switches"
    models: ["AS-*"]
    connector: snmp
    guide: docs/devices/acme.md#switches
    verified: {level: hardware, testedOn: "an AS-24", tonatiuh: "0.4"}
    sees: ["Each port"]
    misses: ["Wi-Fi clients"]
    steps: ["Create a read-only user"]
  acme_router:
    brand: "Acme"
    family: "Routers | with OpenWrt"
    models: ["AR-1", "AR-2"]
    connector: openwrt
    guide: docs/devices/acme.md#routers
    sees: ["Clients"]
    misses: []
    steps: ["Install the ACL"]
  anything_else:
    brand: "any"
    family: "Anything else"
    models: ["*"]
    connector: discovery
    guide: docs/devices/other.md#anything-else
    sees: ["It is seen on the network"]
    misses: ["Everything else"]
    steps: []
'''
ES = '''device.acme_switch.sees.0: {data: {}, text: "Cada puerto"}
device.acme_switch.misses.0: {data: {}, text: "Clientes Wi-Fi"}
'''
GUIDES = {
    'docs/devices/acme.md': '# Acme\n\n## Switches\n\ntext\n\n## Routers\n\ntext\n',
    'docs/devices/other.md': '# Other\n\n## Anything else\n',
    'docs/es/devices/acme.md': '# Acme\n\n<a id="switches"></a>\n## Switches administrables\n\n<a id="routers"></a>\n## Routers\n',
    'docs/es/devices/other.md': '# Otros\n\n<a id="anything-else"></a>\n## Todo lo demás\n',
}

with tempfile.TemporaryDirectory() as root:
    write(root, 'contract/devices.yaml', CATALOG)
    write(root, 'contract/texts/es.yaml', ES)
    for p, t in GUIDES.items():
        write(root, p, t)
    r = run(root)
    check('generates both matrices', r.returncode == 0, r.stderr)
    en = open(os.path.join(root, 'docs/devices/README.md'), encoding='utf-8').read()
    es = open(os.path.join(root, 'docs/es/devices/README.md'), encoding='utf-8').read()
    check('says it is generated and from what', 'release/device_matrix.py' in en and 'contract/devices.yaml' in en, en[:200])
    table = en.split('|---|')[-1]
    check('one row per entry, in catalog order', table.index('Managed switches') < table.index('Routers') < table.index('Anything else'), table)
    check('the guide link is relative to docs/devices/', '(acme.md#switches)' in en and '(other.md#anything-else)' in en)
    check('the verified level, on what and with which version', 'real hardware (an AS-24), Tonatiuh 0.4' in en, en)
    check('not verified says so', 'Not yet' in en)
    check('an upcoming connector says it is coming', 'coming' in en.split('Routers')[1].split('\n')[0], en)
    check('discovery only says so', 'discovery only' in en.lower())
    check('a «|» in a field does not break the table', 'Routers \\| with OpenWrt' in en, en)
    check('what you see and what you don\'t, as columns (audit 0.4, D17)', '| What you see | What you don\'t |' in en and 'Each port' in table and 'Wi-Fi clients' in table, en)
    check('in Spanish, the catalog\'s es texts', 'Cada puerto' in es and 'Clientes Wi-Fi' in es, es)
    check('the Spanish one, in Spanish', 'Todavía no' in es and 'hardware real' in es, es)
    r = run(root, '--check')
    check('--check: up to date passes', r.returncode == 0, r.stdout + r.stderr)
    write(root, 'docs/devices/README.md', en.replace('Managed switches', 'Managed switch'))
    r = run(root, '--check')
    check('--check: a hand edit is red', r.returncode != 0 and 'docs/devices/README.md' in r.stdout + r.stderr, r.stdout + r.stderr)
    run(root)
    write(root, 'docs/devices/acme.md', '# Acme\n\n## Switches\n')
    r = run(root, '--check')
    check('--check: a missing English anchor is red', r.returncode != 0 and 'acme.md#routers' in r.stdout + r.stderr, r.stdout + r.stderr)
    write(root, 'docs/devices/acme.md', GUIDES['docs/devices/acme.md'])
    write(root, 'docs/es/devices/other.md', '# Otros\n\n## Todo lo demás\n')
    r = run(root, '--check')
    check('--check: a missing Spanish anchor is red', r.returncode != 0 and 'es/devices/other.md#anything-else' in r.stdout + r.stderr, r.stdout + r.stderr)
    os.remove(os.path.join(root, 'docs/es/devices/other.md'))
    r = run(root, '--check')
    check('--check: a missing guide file is red', r.returncode != 0 and 'es/devices/other.md' in r.stdout + r.stderr, r.stdout + r.stderr)
with tempfile.TemporaryDirectory() as root:
    r = run(root, '--check')
    check('without a catalog (before Backend\'s is merged) it passes and says so', r.returncode == 0 and 'no contract/devices.yaml' in r.stdout, r.stdout + r.stderr)

# audit 0.4, R29: a tree with backend/ and no catalog is red; a guide outside docs/devices/ is a clean error
with tempfile.TemporaryDirectory() as root:
    os.makedirs(os.path.join(root, 'backend'))
    r = run(root, '--check')
    check('with backend/ and no catalog: red', r.returncode != 0 and 'contract/devices.yaml' in r.stdout + r.stderr, r.stdout + r.stderr)
with tempfile.TemporaryDirectory() as root:
    write(root, 'contract/devices.yaml', CATALOG.replace('guide: docs/devices/other.md#anything-else', 'guide: docs/other.md#anything-else'))
    r = run(root, '--check')
    check('a guide outside docs/devices/: red, without a traceback', r.returncode != 0 and 'Traceback' not in r.stderr and 'docs/other.md' in r.stdout, r.stdout + r.stderr)

print('\ndevice matrix: ' + ('all green' if not failures else f'{failures} red'))
sys.exit(1 if failures else 0)
