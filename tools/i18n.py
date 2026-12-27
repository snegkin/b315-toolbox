#!/usr/bin/env python3
"""Английская версия страницы, сообщений роутера и установщика по словарю lang/en.tsv.
  i18n.py missing              чего нет в словаре
  i18n.py build СТРАНИЦА JSON  собрать en.html и словарь для установщика; непереведённое = ошибка
Словарь: русское<TAB>английское, разделы [page] [router] [setup]. Пробелы по краям сохраняются сами.
% в [router] и [setup]: место для числа, имени и другой подстановки."""
import glob, html, json, re, sys
from html.parser import HTMLParser

CYR = re.compile('[А-Яа-яЁё]')
PAGE = 'router/web/index.html'
ROUTER = ['router/web/api.cgi', 'router/install.sh'] + sorted(glob.glob('router/scripts/*.sh')) + sorted(glob.glob('b315ctl/*.go'))
SETUP = sorted(glob.glob('installer/*.go')) + ['installer/gui.html']


def load():
    d, sec = {'page': {}, 'router': {}, 'setup': {}}, None
    for n, l in enumerate(open('lang/en.tsv', encoding='utf-8'), 1):
        l = l.rstrip('\n')
        if not l or l.startswith('#'):
            continue
        if l[0] == '[':
            sec = l.strip('[]')
            continue
        p = l.split('\t')
        if len(p) != 2 or not p[1]:
            sys.exit(f'lang/en.tsv:{n}: нужны две колонки через табуляцию')
        if p[0] in d[sec] and d[sec][p[0]] != p[1]:
            sys.exit(f'lang/en.tsv:{n}: два разных перевода: {p[0]}')
        d[sec][p[0].replace('\\n', '\n')] = p[1].replace('\\n', '\n')
    return d


def js(s):
    """Куски скрипта: (вид, текст); вид: code, str, tpl, com"""
    out, i, a, n, prev = [], 0, 0, len(s), ''
    def cut(k, j):
        nonlocal a, i
        if a < i:
            out.append(('code', s[a:i]))
        out.append((k, s[i:j]))
        i = a = j
    while i < n:
        c = s[i]
        if s.startswith('//', i) or s.startswith('/*', i):
            j = s.find('\n', i) if s[i + 1] == '/' else s.find('*/', i) + 2
            cut('com', n if j < 0 else j)
            continue
        if c in '\'"`':
            j = i + 1
            while s[j] != c:
                j += 2 if s[j] == '\\' else 1
            cut('tpl' if c == '`' else 'str', j + 1)
            prev = c
            continue
        if c == '/' and (prev in '(,=:[!&|?{};+>' or not prev or re.search(r'\breturn\s*$', s[max(0, i - 9):i])):
            j, cls = i + 1, False
            while s[j] != '/' or cls:
                cls = s[j] == '[' or cls and s[j] != ']'
                j += 2 if s[j] == '\\' else 1
            i, prev = j + 1, '/'
            continue
        if not c.isspace():
            prev = c
        i += 1
    if a < n:
        out.append(('code', s[a:]))
    return out


def unq(lit):
    return re.sub(r'\\(u[0-9a-fA-F]{4}|.)', lambda m: {'n': '\n', 't': '\t'}.get(m[1]) or (chr(int(m[1][1:], 16)) if len(m[1]) == 5 else m[1]), lit[1:-1])


def quo(s, q):
    return q + s.replace('\\', '\\\\').replace(q, '\\' + q).replace('\n', '\\n') + q


class Tr:
    def __init__(s, d):
        s.d, s.miss, s.used = d, [], set()

    def __call__(s, t):
        k = t.strip()
        if not CYR.search(k):
            return t
        s.used.add(k)
        if k not in s.d:
            if k not in s.miss:
                s.miss.append(k)
            return t
        return t.replace(k, s.d[k], 1)


def page(tr):
    src = open(PAGE, encoding='utf-8').read()
    def script(b):
        o = []
        for k, t in js(b):
            if k == 'com':
                continue
            if CYR.search(t):
                if k != 'str':
                    sys.exit('Русский текст вне обычных кавычек: ' + t[:120])
                t = quo(tr(unq(t)), t[0])
            o.append(t)
        return ''.join(o)
    class P(HTMLParser):
        def __init__(s):
            super().__init__(convert_charrefs=False)
            s.o, s.tag, s.js = [], '', ''
        def handle_starttag(s, t, at):
            s.tag, r = t, s.get_starttag_text()
            for k, v in at:
                if v and CYR.search(v):
                    r = r.replace('"' + v + '"', '"' + html.escape(tr(v)) + '"')
            s.o.append(r)
        handle_startendtag = handle_starttag
        def handle_endtag(s, t):
            if t == 'script': # скрипт приходит кусками
                s.o.append(script(s.js)); s.js = ''
            s.o.append(f'</{t}>'); s.tag = ''
        def handle_data(s, d):
            if s.tag == 'script': s.js += d
            else: s.o.append(d if s.tag == 'style' else tr(d))
        def handle_entityref(s, n): s.o.append(f'&{n};')
        def handle_charref(s, n): s.o.append(f'&#{n};')
        def handle_decl(s, d): s.o.append(f'<!{d}>')
        def handle_comment(s, d): pass
    p = P(); p.feed(src); p.close()
    return ''.join(p.o).replace('<html lang="ru">', '<html lang="en">')


def norm(t):
    t = re.sub(r'\$\(\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*\)\)|\$\((?:[^()]|\([^()]*\))*\)|\$\{[^}]*\}|\$[A-Za-z0-9_]+|%[.0-9]*[a-z]', '%', t)
    return t.replace('\\n', '\n').replace('\\r', '\r').replace('\\"', '"').strip()


def strings(files):
    """Русские строки из shell и Go, подстановки заменены на %"""
    o = []
    for f in files:
        if f.endswith('_test.go'):
            continue
        for l in open(f, encoding='utf-8'):
            l = re.sub(r'(^|\s)//\s.*$' if f.endswith('.go') else r'(^|[\s;])#\s.*$', '', l.rstrip('\n'))
            for m in re.finditer(r'"((?:[^"\\]|\\.)*)"|`([^`]*)`|\'([^\']*)\'', l):
                t = m[1] or m[2] or m[3] or ''
                m2 = re.search(r'\\?"err\\?":\\?"(.*?)\\?"', t)
                t = norm(m2[1] if m2 else t)
                if CYR.search(t) and t not in o:
                    o.append(t)
    return o


def main():
    d = load(); mode = sys.argv[1]
    tr = Tr(d['page']); en = page(tr)
    miss = {'page': tr.miss, 'router': [], 'setup': []}
    for sec, files in (('router', ROUTER), ('setup', SETUP)):
        miss[sec] = [t for t in strings(files) if t not in d[sec] and not (sec == 'setup' and t in d['router'])]
    bad = [k for sec in ('router', 'setup') for k, v in d[sec].items() if k.count('%') != v.count('%')]
    if mode == 'missing':
        for sec, l in miss.items():
            print(f'[{sec}]'); print('\n'.join(t.replace('\n', '\\n') for t in l))
        return
    for sec, l in miss.items():
        for t in l:
            print(f'Нет перевода [{sec}]: {t}')
    for k in bad:
        print('Число % не совпадает:', k)
    if any(miss.values()) or bad:
        sys.exit('Дополните lang/en.tsv')
    if CYR.search(en):
        sys.exit('В английской странице осталось русское: ' + en[max(0, CYR.search(en).start() - 60):][:160])
    old = {k for k in d['page'] if k not in tr.used}
    if old:
        print('Лишнее в [page]:', '; '.join(sorted(old)))
    r = d['router']
    if en.count('RDICT={}') != 1:
        sys.exit('На странице нет места для словаря: RDICT={}')
    en = en.replace('RDICT={}', 'RDICT=' + json.dumps(r, ensure_ascii=False, separators=(',', ':')).replace('</', '<\\/'))
    open(sys.argv[2], 'w', encoding='utf-8').write(en)
    json.dump({**r, **d['setup']}, open(sys.argv[3], 'w', encoding='utf-8'), ensure_ascii=False)


main()
