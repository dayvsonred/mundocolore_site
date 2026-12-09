from PIL import Image, ImageDraw


def format_brl(cents):
    whole, fraction = divmod(cents, 100)
    return 'R$ ' + f'{whole:,}'.replace(',', '.') + f',{fraction:02d}'


def installment_values(total, count):
    base, remainder = divmod(total, count)
    return [base + (index < remainder) for index in range(count)]


def render_online(renderer, label):
    label.validate(); data = label.data
    parts = []; width = renderer.WIDTH; margin = renderer.MARGIN
    def text(value, size=20, bold=False):
        font = renderer.font(size, bold)
        if value == '':
            parts.append(('',font,size+9)); return
        measure = ImageDraw.Draw(Image.new('1', (width, 1), 1))
        line = ''
        for char in str(value):
            if measure.textlength(line + char, font=font) > width - 2 * margin:
                parts.append((line, font, size + 9)); line = ''
            line += char
        if line: parts.append((line, font, size + 9))
    def gap(): parts.append((None, None, 15))
    text(data['customer_name'], 54, True); text(data['neighborhood']); gap()
    if data['kind'] == 'label':
        product = data.get('product') or next((item for item in data.get('items', []) if item.get('id') == data.get('item_id')), None)
        if product:
            text(f"CÓDIGO: {product['code']}",20,True)
            text(f"TAMANHO: {product['size']}  COR: {product['color']}",20)
            gap()
    text(data['order_name'], 22, True); gap()
    if data['kind'] == 'order':
        mode = data.get('receipt_mode', 'all')
        if mode == 'checked': text('PEÇAS BIPADAS', 22, True); gap()
        if mode == 'latest': text('ÚLTIMAS PEÇAS BIPADAS', 22, True); gap()
        for number, item in enumerate(data.get('items', []), 1):
            text(f"{number}. {item.get('description') or 'Descrição não cadastrada'}", 20, True)
            text(f"ROUPA: {item['code']}  COR: {item['color']}  TAM: {item['size']}", 19)
            text('')
            text(item.get('barcode') or 'Código de barras não informado')
            text('')
            text(format_brl(item['sale_price_cents']), 22, True)
            gap()
        gap()
        text('VALOR TOTAL', 24, True)
        total = sum(item['sale_price_cents'] for item in data.get('items', []))
        text(format_brl(total), 26, True)
        gap()
        text('VALOR PARCELA', 24, True)
        schedule = data.get('installment_schedule')
        if schedule and any(row.get('due_date') for row in schedule):
            for row in schedule:
                due = '/'.join(reversed(row['due_date'].split('-'))) if row.get('due_date') else ''
                value = format_brl(row['amount_cents']).replace(' ', '')
                text(f"{row['number']}ª {value}  - {due}", 22, True)
        else:
            for number, value in enumerate(installment_values(total, data['installments']), 1):
                text(f'{number}X {format_brl(value)}', 22, True)
        gap()
    qr = renderer.qr_image(label)
    bars = renderer.barcode_image(label) if data['kind'] == 'label' else None
    # Size is derived from all lines; long receipts never clip at a fixed height.
    height = 30 + sum(p[2] for p in parts) + qr.height + 140 + (bars.height + 45 if bars else 0)
    image = Image.new('1', (width, height), 1); draw = ImageDraw.Draw(image); y = 12
    for value, font, step in parts:
        if value is not None: draw.text((margin, y), value, font=font, fill=0, anchor='lt')
        y += step
    if bars:
        image.paste(bars, ((width-bars.width)//2, y)); y += bars.height + 7
        draw.text((margin, y), label.barcode, font=renderer.font(20), fill=0, anchor='lt'); y += 35
    image.paste(qr, ((width-qr.width)//2, y)); y += qr.height + 12
    draw.text((margin, y), label.uuid[:24], font=renderer.font(18), fill=0, anchor='lt'); y += 25
    draw.text((margin, y), label.uuid[24:], font=renderer.font(18), fill=0, anchor='lt'); y += 25
    draw.text((margin, y), label.display_date, font=renderer.font(18), fill=0, anchor='lt'); y += 32
    return image.crop((0, 0, width, y))
