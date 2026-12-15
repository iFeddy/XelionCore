"""Importa categorías HTML guardadas desde la tienda Gamigo ES a MySQL (tShopItem).

Uso:
    python scripts/import_gamigo_store.py ../Gamigo_Store
"""
import html as html_lib
import os
import re
import struct
import subprocess
import sys
import unicodedata


def crypt(buf: bytearray) -> None:
    n = len(buf)
    if n == 0:
        return
    key = n & 0xFF
    al = key
    ecx = n - 1
    while ecx >= 0:
        buf[ecx] ^= al
        al = ((ecx & 0xFF) * 11) & 0xFF
        al ^= ((ecx & 0x0F) + 0x55) & 0xFF
        al ^= key
        al ^= 0xAA
        key = al
        ecx -= 1


def read_shn_rows(path: str):
    raw = bytearray(open(path, 'rb').read())
    mode = struct.unpack_from('<I', raw, 28)[0]
    body = bytearray(raw[36:])
    if mode == 1:
        crypt(body)
    recs, rsz, cols = struct.unpack_from('<III', body, 4)
    col_defs = []
    cur = 2
    for i in range(cols):
        name = bytes(body[16 + i * 56:16 + i * 56 + 48]).rstrip(b'\0').decode('latin1')
        ct, cs = struct.unpack_from('<II', body, 16 + i * 56 + 48)
        col_defs.append((name, cur, ct, cs))
        cur += cs
    off = 16 + cols * 56
    rows = []
    for _ in range(recs):
        rlen = struct.unpack_from('<H', body, off)[0]
        row = body[off:off + rlen]
        d = {}
        for cname, coff, ct, cs in col_defs:
            if ct in (9, 26):
                d[cname] = bytes(row[coff:coff + cs]).split(b'\0', 1)[0].decode('cp1252', 'replace').strip()
            elif ct in (1, 12) and cs == 1:
                d[cname] = row[coff]
            elif ct in (2, 13) and cs == 2:
                d[cname] = struct.unpack_from('<H', row, coff)[0]
            elif ct in (3, 11, 14) and cs == 4:
                d[cname] = struct.unpack_from('<I', row, coff)[0]
        rows.append(d)
        off += rlen
    return rows


def norm(s: str) -> str:
    s = unicodedata.normalize('NFKD', s).encode('ascii', 'ignore').decode('ascii').lower().strip()
    s = re.sub(r'[^a-z0-9]+', ' ', s).strip()
    return s


def strip_parens(s: str) -> str:
    s = re.sub(r'\[[^\]]*\]', ' ', s)
    s = re.sub(r'\([^)]*\)', ' ', s)
    return norm(s)


def extract_duration_hints(title: str):
    t = norm(title)
    if 'permanente' in t or 'perm' in t:
        return ['_p', '_perm', '_00', '']
    m = re.search(r'(\d+)\s*dia', t)
    if m:
        d = m.group(1)
        return [f'_{d}d', f'_{d}', f'd{d}', f'{d}d']
    m = re.search(r'(\d+)\s*hora', t)
    if m:
        h = m.group(1)
        return [f'_{h}h', f'_{h}']
    return ['']


def unwrap_view_source(raw: str) -> str:
    lines = re.findall(r'<td class="line-content">(.*?)</td>', raw, re.S)
    if lines:
        return html_lib.unescape('\n'.join(re.sub(r'<[^>]+>', '', ln) for ln in lines))
    return raw


def mysql_query(sql: str) -> str:
    proc = subprocess.run(
        ['mysql', '-h', '127.0.0.1', '-P', '3306', '-u', 'root', '--default-character-set=utf8mb4', '-N', 'xelion_online'],
        input=sql.encode('utf-8'),
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=True,
    )
    return proc.stdout.decode('utf-8', 'replace')


def sql_escape(s: str) -> str:
    return s.replace('\\', '\\\\').replace("'", "\\'")


def main():
    store_dir = sys.argv[1] if len(sys.argv) > 1 else '../Gamigo_Store'

    # 1. Load categories from MySQL
    cat_out = mysql_query("SELECT nCategoryID, sName FROM tShopCategory;")
    cat_by_norm = {}
    for line in cat_out.strip().splitlines():
        parts = line.split('\t')
        if len(parts) == 2:
            cat_by_norm[norm(parts[1])] = (int(parts[0]), parts[1])

    # 2. Load SHN indexes
    xelion_items = read_shn_rows('data/ItemInfo.shn')
    valid_inx_lower = {r['InxName'].lower(): r['InxName'] for r in xelion_items if r.get('InxName')}
    id_to_inx = {r['ID']: r['InxName'] for r in xelion_items if r.get('InxName')}

    itemshop_rows = read_shn_rows('data/ItemShop.shn')
    goods_to_entries = {}
    inx_to_goods = {}
    all_shop_inx = []
    for r in itemshop_rows:
        g = r['goodsNo']
        inx = r['InxName']
        lot = r['Lot'] or 1
        if inx.lower() not in valid_inx_lower:
            continue
        canon_inx = valid_inx_lower[inx.lower()]
        goods_to_entries.setdefault(g, []).append((canon_inx, lot))
        if canon_inx.lower() not in inx_to_goods:
            inx_to_goods[canon_inx.lower()] = (g, canon_inx, lot)
            all_shop_inx.append((canon_inx.lower(), g, canon_inx, lot))

    view_name_to_goods = {}
    for r in read_shn_rows('data/ItemShopView.shn'):
        g = r['goodsNo']
        nm = norm(r.get('Name', ''))
        if nm and g in goods_to_entries:
            inx, lot = goods_to_entries[g][0]
            view_name_to_goods[nm] = (g, inx, lot)

    es_exact_to_inx = {}
    es_base_to_inxs = {}
    es_id_to_inx = {}
    es_iteminfo_path = '../Gamigo/Games/FiestaOnline/ES/ressystem/ItemInfo.shn'
    if os.path.exists(es_iteminfo_path):
        for r in read_shn_rows(es_iteminfo_path):
            inx = r.get('InxName', '')
            if not inx or inx.lower() not in valid_inx_lower:
                continue
            canon_inx = valid_inx_lower[inx.lower()]
            es_id_to_inx[r['ID']] = canon_inx
            nm = norm(r.get('Name', ''))
            if nm:
                es_exact_to_inx.setdefault(nm, []).append(canon_inx)
            bnm = strip_parens(r.get('Name', ''))
            if bnm:
                es_base_to_inxs.setdefault(bnm, []).append(canon_inx)

    def pick_best_from_inxs(inxs, title):
        hints = extract_duration_hints(title)
        candidates = []
        for inx in inxs:
            m = inx_to_goods.get(inx.lower())
            if m:
                candidates.append(m)
        if not candidates:
            return None
        for h in hints:
            if not h:
                continue
            for c in candidates:
                if c[1].lower().endswith(h) or h in c[1].lower():
                    return c
        return candidates[0]

    def resolve_item(title: str, img_url: str):
        nt = norm(title)
        # 1. Exact ItemShopView.shn name
        if nt in view_name_to_goods:
            return view_name_to_goods[nt]
        # 2. Exact Gamigo ES ItemInfo.shn name
        if nt in es_exact_to_inx:
            res = pick_best_from_inxs(es_exact_to_inx[nt], title)
            if res:
                return res
        # 3. Image filename prefix (UUID stripped)
        if img_url:
            fname = img_url.rsplit('/', 1)[-1]
            prefix = re.sub(r'_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.[a-z0-9]+$', '', fname, flags=re.I)
            prefix = re.sub(r'_icn$', '', prefix, flags=re.I)
            if prefix.isdigit():
                num = int(prefix)
                if num in goods_to_entries:
                    inx, lot = goods_to_entries[num][0]
                    return (num, inx, lot)
                if num in id_to_inx and id_to_inx[num].lower() in inx_to_goods:
                    return inx_to_goods[id_to_inx[num].lower()]
                if num in es_id_to_inx and es_id_to_inx[num].lower() in inx_to_goods:
                    return inx_to_goods[es_id_to_inx[num].lower()]
            elif len(prefix) >= 4:
                pl = prefix.lower()
                if pl in inx_to_goods:
                    return inx_to_goods[pl]
                pref_matches = [c[2] for c in all_shop_inx if c[0].startswith(pl)]
                if pref_matches:
                    res = pick_best_from_inxs(pref_matches, title)
                    if res:
                        return res
        # 4. Base title without parentheses
        bt = strip_parens(title)
        if bt and bt in es_base_to_inxs:
            res = pick_best_from_inxs(es_base_to_inxs[bt], title)
            if res:
                return res
        return None

    # 3. Process all HTML files in store_dir
    html_files = sorted(f for f in os.listdir(store_dir) if f.lower().endswith('.html'))
    sql_statements = []
    total_parsed = 0
    total_matched = 0

    for fname in html_files:
        base_norm = norm(os.path.splitext(fname)[0].replace('_', ' '))
        cat_entry = cat_by_norm.get(base_norm)
        if not cat_entry:
            print(f'[SKIP] {fname}: no matching category in tShopCategory for {base_norm!r}')
            continue
        cat_id, cat_name = cat_entry

        raw = open(os.path.join(store_dir, fname), 'r', encoding='utf-8', errors='replace').read()
        src = unwrap_view_source(raw)
        body = src[src.find('<body'):] if '<body' in src else src

        seen_goods = set()
        parsed_cnt = 0
        matched_cnt = 0
        unmatched_samples = []
        sort_order = 1

        # Clear existing items for this category before re-importing cleanly
        sql_statements.append(f"DELETE FROM tShopItem WHERE nCategoryID = {cat_id};")

        for li in re.findall(r'<li[^>]*>.*?</li>', body, re.S):
            if 'class="buybutton"' not in li:
                continue
            m_img = re.search(r'<img[^>]+src="(https://assets\.[^"]+itemshop-article/[^"]+)"', li, re.I)
            m_title = re.search(r'<div class="itemtitle">\s*<a[^>]*>(.*?)</a>', li, re.S | re.I)
            m_price = re.search(r'<div class="moneybox">\s*<a[^>]*>(.*?)</a>', li, re.S | re.I)
            if not m_title:
                continue
            parsed_cnt += 1
            title = re.sub(r'\s+', ' ', re.sub(r'<[^>]+>', '', m_title.group(1))).strip()
            price_html = m_price.group(1) if m_price else ''
            price_raw = re.sub(r'<[^>]+>', ' ', price_html)
            nums = [int(x) for x in re.findall(r'\d+', price_raw.replace('.', '').replace(',', ''))]
            price = nums[-1] if nums else 0
            orig_price = nums[0] if len(nums) >= 2 and nums[0] > price else 0
            discount_pct = int(round((1 - price / orig_price) * 100)) if orig_price > price > 0 else 0
            is_slime = 'slime' in price_html.lower()
            is_new = 1 if ('stoerer new' in li.lower() or 'stoerer top' in li.lower()) else 0
            img = m_img.group(1) if m_img else ''

            match = resolve_item(title, img)
            if not match:
                if len(unmatched_samples) < 5:
                    unmatched_samples.append(title)
                continue

            goods_no, item_inx, lot = match
            if goods_no in seen_goods:
                continue
            seen_goods.add(goods_no)
            matched_cnt += 1

            pxc = 0 if is_slime else price
            opxc = 0 if is_slime else orig_price
            psc = price if is_slime else 0
            opsc = orig_price if is_slime else 0
            tags = []
            if discount_pct > 0:
                tags.append('Ofertas')
            if is_new:
                tags.append('Nuevo')
            tags_str = ','.join(tags)

            sql_statements.append(
                f"INSERT INTO tShopItem "
                f"(nCategoryID, nGoodsNo, sItemInx, nQuantity, sTags, "
                f"nPriceXelionCoins, nOriginalPriceXelionCoins, nPriceSlimeCoins, nOriginalPriceSlimeCoins, "
                f"nDiscountPct, bIsNew, sImagePath, nStock, nMaxPerAccount, bActive, nSortOrder) VALUES "
                f"({cat_id}, {goods_no}, '{sql_escape(item_inx)}', {lot}, '{sql_escape(tags_str)}', "
                f"{pxc}, {opxc}, {psc}, {opsc}, {discount_pct}, {is_new}, '{sql_escape(img)}', -1, 0, 1, {sort_order});"
            )
            sort_order += 1

        total_parsed += parsed_cnt
        total_matched += matched_cnt
        print(f'[OK] {fname} -> cat {cat_id} ({cat_name}): parsed={parsed_cnt}, imported={matched_cnt}')
        if unmatched_samples:
            print(f'     unmatched sample: {unmatched_samples}')

    if sql_statements:
        mysql_query('\n'.join(sql_statements))
    count_out = mysql_query("SELECT c.sName, COUNT(i.nShopItemID) FROM tShopCategory c LEFT JOIN tShopItem i ON i.nCategoryID = c.nCategoryID GROUP BY c.nCategoryID, c.sName HAVING COUNT(i.nShopItemID) > 0 ORDER BY c.nSortOrder;")
    print('--- DB Summary ---')
    print(count_out.strip())


if __name__ == '__main__':
    main()
