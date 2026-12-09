from datetime import datetime
from uuid import uuid4
from types import SimpleNamespace
import json
import pytest

from src.domain.entities.online_document import OnlineDocument
from src.domain.entities.printer import PrintReceipt
from src.application.services.rendering import LabelRenderer
from src.application.services.escpos import EscPosEncoder
from src.application.services.online_printing import OnlinePrinting
from src.infrastructure.persistence.sqlite_store import SQLiteStore
from src.infrastructure.mundocolore import MundoColoreClient


def document(kind='label', count=2):
    return {'kind':kind,'verification_id':str(uuid4()),'document_id':str(uuid4()),'barcode':'7900333550780',
        'customer_name':'MARIA APARECIDA DA SILVA COM NOME COMPLETO','neighborhood':'BAIRRO COM NOME MAIOR QUE VINTE CARACTERES',
        'order_name':'PEDIDO COMPLETO VERÃO 2026','qr_content':'https://mundocolorestore.com/pedido-publico/'+'a'*64,
        'created_at':datetime.now().astimezone().isoformat(),'printed_at':datetime.now().astimezone().isoformat(),
        'item_id':'unit1','items':[{'code':'47107','color':'000106','size':'U','description':'CALCINHA EM MEIA MALHA','bipado':False,
            'barcode':'7900333550780','sale_price_cents':4750} for _ in range(count)]}


def test_refresh_order_keeps_the_selected_customer_and_gets_new_server_prices(tmp_path):
    store=SQLiteStore(tmp_path/'refresh.db'); calls=[]
    current={'id':'old','status':'ready','client_id':'c1','order_id':'o1','ean':'7900333550780'}
    updated={'id':'new','status':'ready','client_id':'c1','order_id':'o1','document':document('order')}
    updated['document']['items'][0]['sale_price_cents']=10400
    def request(path,method='GET',body=None):
        calls.append((path,method,body))
        if path.endswith('/old'): return current
        if path == '/printing/verifications':
            return {'id':'new','status':'needs_selection','candidates':[
                {'client_id':'another','order_id':'o1'}, {'client_id':'c1','order_id':'o1'}]}
        assert body == {'client_id':'c1','order_id':'o1'}
        return updated
    online=OnlinePrinting(SimpleNamespace(store=store),SimpleNamespace(request=request))
    assert online.refresh_order('old')['document']['items'][0]['sale_price_cents']==10400
    assert len(calls)==3 and calls[-1][0].endswith('/new/selection')
    assert not any(path.endswith('/prints') for path,_,_ in calls)


def test_refresh_order_never_switches_to_another_customer(tmp_path):
    store=SQLiteStore(tmp_path/'refresh.db')
    def request(path,method='GET',body=None):
        if path.endswith('/old'):
            return {'status':'ready','client_id':'c1','order_id':'o1','ean':'7900333550780'}
        return {'status':'ready','client_id':'another','order_id':'o1'}
    online=OnlinePrinting(SimpleNamespace(store=store),SimpleNamespace(request=request))
    with pytest.raises(ValueError, match='Faça uma nova busca'):
        online.refresh_order('old')


def test_installment_dates_render_after_amount_and_legacy_documents_stay_undated(monkeypatch):
    from PIL import ImageDraw
    values=[]; original=ImageDraw.ImageDraw.text
    def capture(self,xy,text,*args,**kwargs):
        values.append(text);return original(self,xy,text,*args,**kwargs)
    monkeypatch.setattr(ImageDraw.ImageDraw,'text',capture)
    doc=document('order',1);doc['items'][0]['sale_price_cents']=79300;doc['installments']=3
    doc['installment_schedule']=[
        {'number':1,'amount_cents':26434,'due_date':'2026-11-10'},
        {'number':2,'amount_cents':26433,'due_date':'2026-12-10'},
        {'number':3,'amount_cents':26433,'due_date':'2027-01-09'}]
    LabelRenderer().render(OnlineDocument(doc))
    assert '2ª R$264,33  - 10/12/2026' in values
    assert '3ª R$264,33  - 09/01/2027' in values
    values.clear();del doc['installment_schedule'];LabelRenderer().render(OnlineDocument(doc))
    assert '2X R$ 264,33' in values and not any('10/12/2026' in value for value in values)


@pytest.mark.parametrize('mutation',['amount','date','count','number','type'])
def test_invalid_installment_schedule_is_rejected(mutation):
    doc=document('order',1);doc['installments']=1
    doc['installment_schedule']=[{'number':1,'amount_cents':4750,'due_date':'2026-11-10'}]
    if mutation=='amount':doc['installment_schedule'][0]['amount_cents']=4749
    if mutation=='date':doc['installment_schedule'][0]['due_date']='2026-02-30'
    if mutation=='count':doc['installment_schedule']=[]
    if mutation=='number':doc['installment_schedule'][0]['number']=2
    if mutation=='type':doc['installment_schedule'][0]['due_date']=False
    with pytest.raises(ValueError):OnlineDocument(doc).validate()


def test_full_names_and_long_receipt_render_without_clipping():
    renderer=LabelRenderer(); label=OnlineDocument(document())
    label.validate(); image=renderer.render(label)
    assert image.width==384 and image.height>500
    receipt=OnlineDocument(document('order',205)); receipt.validate()
    long=renderer.render(receipt)
    assert long.height>10000 and long.width==384
    assert EscPosEncoder(renderer).encode(receipt,'native',long).startswith(b'\x1b@')


def test_complete_order_prints_each_barcode_sale_price_blank_lines_and_total(monkeypatch):
    from PIL import ImageDraw
    captured = []
    draw_text = ImageDraw.ImageDraw.text
    def capture(self, xy, text, *args, **kwargs):
        captured.append((text, xy[1]))
        return draw_text(self, xy, text, *args, **kwargs)
    monkeypatch.setattr(ImageDraw.ImageDraw, 'text', capture)
    doc = document('order')
    doc['items'] = [
        {'code':'4545','color':'1245','size':'P','description':'descricao NNNN','barcode':'7900333644762','sale_price_cents':4750},
        {'code':'4546','color':'106','size':'M','description':'Outro produto','barcode':'7900333550780','sale_price_cents':73694},
    ]
    doc['total_sale_price_cents'] = 78444
    image = LabelRenderer().render(OnlineDocument(doc))
    values = [value for value, _ in captured]
    assert image.width == 384
    assert values.index('1. descricao NNNN') < values.index('7900333644762') < values.index('R$ 47,50')
    assert values.index('2. Outro produto') < values.index('7900333550780') < values.index('R$ 736,94')
    assert values.index('R$ 736,94') < values.index('VALOR TOTAL') < values.index('R$ 784,44')
    positions = dict(captured)
    assert positions['7900333644762'] - positions['ROUPA: 4545  COR: 1245  TAM: P'] >= 57
    assert positions['R$ 47,50'] - positions['7900333644762'] >= 58
    assert not any('Valor de venda:' in value for value in values)


def test_order_preserves_repeated_units_zero_price_and_missing_barcode(monkeypatch):
    from PIL import ImageDraw
    values=[]; draw_text=ImageDraw.ImageDraw.text
    def capture(self, xy, text, *args, **kwargs):
        values.append(text)
        return draw_text(self, xy, text, *args, **kwargs)
    monkeypatch.setattr(ImageDraw.ImageDraw, 'text', capture)
    doc=document('order',3)
    doc['items'][2].update(barcode='',sale_price_cents=0)
    LabelRenderer().render(OnlineDocument(doc))
    assert values.count('R$ 47,50') == 2
    assert 'R$ 0,00' in values and 'R$ 95,00' in values
    assert 'Código de barras não informado' in values


@pytest.mark.parametrize('value',[None,-1,47.50,True,'4750'])
def test_order_rejects_missing_or_invalid_sale_prices(value):
    doc=document('order',1); doc['items'][0]['sale_price_cents']=value
    with pytest.raises(ValueError,match='Valor de venda'):
        LabelRenderer().render(OnlineDocument(doc))


def test_order_rejects_total_that_does_not_match_items():
    doc=document('order',2); doc['total_sale_price_cents']=4750
    with pytest.raises(ValueError,match='Total do pedido divergente'):
        LabelRenderer().render(OnlineDocument(doc))


def test_receipt_currency_groups_thousands_without_float_rounding():
    from src.application.services.online_rendering import format_brl
    assert format_brl(0) == 'R$ 0,00'
    assert format_brl(78444) == 'R$ 784,44'
    assert format_brl(123456789) == 'R$ 1.234.567,89'


def test_encrypted_login_restore_and_logout(tmp_path):
    client=MundoColoreClient(tmp_path)
    client._request=lambda path,*args,**kwargs: {'token':'test-token'} if path=='/login' else {'is_admin':True}
    client.login('admin@example.invalid','test-secret',True)
    assert b'test-secret' not in client.path.read_bytes() and b'test-token' not in client.path.read_bytes()
    restored=MundoColoreClient(tmp_path);restored._request=lambda *args,**kwargs:{'is_admin':True}
    assert restored.restore()=='admin@example.invalid' and restored.token=='test-token'
    restored.logout(); assert not restored.path.exists()


def test_print_result_is_retried_without_printing_again(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db');prints=[];sent=[];offline=[True];doc=document()
    class API:
        def request(self,path,method='GET',body=None):
            if path.endswith('/prints'):
                return {'print_id':'stable-print','status':'prepared','document':doc.copy()}
            if offline[0]: raise ValueError('offline')
            sent.append(body);return {'status':body['status']}
    controller=SimpleNamespace(store=store,selected=SimpleNamespace(transport='windows'),transport=object(),
        print=lambda label,mode: (prints.append(label.to_dict()) or PrintReceipt('sent_spooler','Aceito pelo spooler',job_id='123')))
    online=OnlinePrinting(controller,API());result=online.print('v1')
    assert 'pendente' in result['message'] and len(prints)==1
    offline[0]=False;online.sync()
    assert len(prints)==1 and sent[0]['status']=='sent_spooler' and not store.cloud_rows()
    try:online.print('v1')
    except ValueError:pass
    except Exception as exc:assert 'Tentativa já iniciada' in str(exc)
    assert len(prints)==1


def test_interrupted_send_is_reported_uncertain_without_resend(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db');doc=document();store.cloud_begin('interrupted',doc);sent=[]
    api=SimpleNamespace(request=lambda path,method,body: sent.append(body) or {})
    online=OnlinePrinting(SimpleNamespace(store=store),api)
    online.sync()
    assert sent[0]['status']=='uncertain' and not store.cloud_rows()


def test_online_job_can_be_loaded_from_existing_history(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db');label=OnlineDocument(document())
    key=store.create_job(label,SimpleNamespace(name='Simulador',transport='mock'),'raster')
    restored=store.label_for_job(key)
    assert isinstance(restored,OnlineDocument) and restored.uuid==label.uuid


def test_cloud_login_and_document_page_build_without_network(tmp_path):
    from src.main import create_controller
    from src.presentation.views.dashboard import DashboardApp
    controller,renderer=create_controller(tmp_path)
    app=DashboardApp(controller,renderer,tmp_path)
    app.withdraw()
    try:
        app.update_idletasks()
        assert app.current_page=='Mundo Colore' and hasattr(app,'login_email')
        app.cloud.token='test-token';app.cloud.email='admin@example.invalid'
        data=document();data.update({'checked_count':0,'total_count':2})
        app.online_data={'id':'v1','verification_id':data['verification_id'],'status':'ready','document':data}
        app.show_page('Mundo Colore');app.update_idletasks()
        assert app.online_image.width==384
    finally:
        app.executor.shutdown(wait=True)
        app.destroy()


def test_edited_headings_are_printed_without_changing_product_or_qr(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db'); doc=document(); sent=[]; requests=[]
    class API:
        def request(self,path,method='GET',body=None):
            requests.append(body)
            if path.endswith('/prints'):
                return {'print_id':str(uuid4()),'status':'prepared','document':doc.copy()}
            return {}
    controller=SimpleNamespace(store=store,selected=SimpleNamespace(transport='windows'),transport=object(),
        print=lambda label,mode: (sent.append(label.data) or PrintReceipt('sent_spooler','OK')))
    online=OnlinePrinting(controller,API())
    edits={'customer_name':' NOVO NOME ','neighborhood':'NOVO BAIRRO','order_name':'NOVO PEDIDO',
           'barcode':'0000000000000','qr_content':'https://wrong.invalid','item_id':'another-unit'}
    online.print('v1',reprint_item='unit1',presentation=edits)
    assert sent[0]['customer_name']=='NOVO NOME' and sent[0]['neighborhood']=='NOVO BAIRRO'
    assert sent[0]['order_name']=='NOVO PEDIDO'
    for key in ('barcode','qr_content','item_id','verification_id','items'):
        assert sent[0][key]==doc[key]
    assert requests[0]['reprint'] and requests[0]['item_id']=='unit1'
    assert doc['customer_name']!='NOVO NOME'
    before=len(requests)
    with pytest.raises(ValueError): online.print('v1',presentation={'customer_name':' '})
    assert len(requests)==before and len(sent)==1


def test_barcode_debounce_threshold_reset_busy_and_cancellation(tmp_path):
    from src.presentation.online_page import OnlinePageMixin
    class Value:
        def __init__(self,value): self.value=value
        def get(self): return self.value
        def set(self,value): self.value=value
    class Harness(OnlinePageMixin):
        def __init__(self):
            self.scan_timer=None; self.online_preview_timer=None; self.online_generation=1
            self.auto_search=Value(True); self.auto_order=Value(False); self.scan_code=Value('123456')
            self.cloud=SimpleNamespace(token='token'); self.closing=False; self.busy=False
            self.current_page='Mundo Colore'; self.timers={}; self.serial=0; self.searches=[]
        def after(self,delay,callback):
            self.serial+=1; self.timers[self.serial]=(delay,callback); return self.serial
        def after_cancel(self,timer): self.timers.pop(timer,None)
        def online_search(self,kind): self.searches.append((self.scan_code.get(),kind))
        def fire(self):
            _,(_,callback)=self.timers.popitem(); callback()
    app=Harness(); app.schedule_online_search(); assert not app.timers
    app.scan_code.set('1234567'); app.schedule_online_search()
    old=app.scan_timer; assert app.timers[old][0]==4000
    app.scan_code.set('7900333917484'); app.schedule_online_search()
    assert old not in app.timers and app.timers[app.scan_timer][0]==4000
    app.busy=True; app.fire(); assert not app.searches and app.timers[app.scan_timer][0]==250
    app.busy=False; app.auto_order.set(True); app.fire()
    assert app.searches==[('7900333917484','order')]
    app.schedule_online_search(); app.auto_search.set(False); app.fire(); assert len(app.searches)==1
    app.auto_search.set(True); app.schedule_online_search(); app.pause_online(); assert not app.timers
    app.schedule_online_search(); app.current_page='Dashboard'; app.fire(); assert len(app.searches)==1


def test_cloud_modes_edits_reprint_and_stale_responses(tmp_path):
    from src.main import create_controller
    from src.presentation.views.dashboard import DashboardApp
    controller,renderer=create_controller(tmp_path)
    app=DashboardApp(controller,renderer,tmp_path); app.withdraw()
    try:
        app.cloud.token='test-token'; app.cloud.email='admin@example.invalid'
        app.scan_code.set('7900333550780')
        app.auto_label.set(True); app.online_mode_changed('label')
        app.auto_order.set(True); app.online_mode_changed('order')
        assert not app.auto_label.get() and app.auto_order.get()
        assert controller.store.setting('cloud_auto_mode')=='order'
        app.auto_order.set(False); app.online_mode_changed('order')
        assert not app.auto_label.get() and controller.store.setting('cloud_auto_mode')==''
        doc=document(); doc.update(checked_count=0,total_count=2)
        data={'id':'v1','verification_id':doc['verification_id'],'status':'ready','document':doc}
        app.online_loaded(data)
        assert '7900333550780' in app.found_code.get()
        original=app.online_image.tobytes()
        app.online_fields['customer_name'].set('NOME EDITADO')
        app.refresh_online_preview()
        assert app.online_image.tobytes()!=original
        pending=[]; prints=[]
        app.run_task=lambda function,callback=None,**kwargs: pending.append((function,callback))
        app.online.print=lambda vid,**kwargs: prints.append((vid,kwargs)) or {}
        app.last_online_status='sent_spooler'; app.last_online_item='unit1'
        app.allow_reprint.set(True)
        app.online_print(reprint=True); pending.pop()[0]()
        assert prints[0][1]['presentation']['customer_name']=='NOME EDITADO'
        assert prints[0][1]['reprint_item']=='unit1'
        assert prints[0][1]['allow_reprint'] is True
        app.online_loaded(data)
        assert app.online_fields['customer_name'].get()=='NOME EDITADO'
        app.online_search('label'); _,response=pending.pop()
        app.scan_code.set('7900333917484'); response(data)
        assert app.online_data is None and app.online_image is None and len(prints)==1
        app.online_fields['customer_name'].set('')
        app.online_loaded(data);app.refresh_online_preview()
        # A new verification resets edits. Invalid edits then clear the previous image.
        app.online_fields['customer_name'].set('');app.refresh_online_preview()
        assert app.online_image is None
        automatic=[]
        app.online_print=lambda **kwargs: automatic.append(app.online_data['document']['kind'])
        app.auto_order.set(True); app.online_mode_changed('order')
        app.online_loaded(data,True); assert automatic==[]
        order=document('order');order.update(checked_count=0,total_count=2)
        order_data={'id':'v2','verification_id':order['verification_id'],'status':'ready','document':order}
        app.online_loaded(order_data,True); assert automatic==['order']
        app.online_loaded(order_data); assert automatic==['order']
        app.auto_label.set(True);app.online_mode_changed('label')
        app.online_loaded(data,True); assert automatic==['order','label']
        app.online_loaded({'id':'v3','status':'needs_selection','candidates':[]},True)
        assert automatic==['order','label']
    finally:
        app.pause_online();app.executor.shutdown(wait=True);app.destroy()


@pytest.mark.parametrize('neighborhood',[None,'','   '])
def test_empty_neighborhood_and_scanned_product_are_rendered(tmp_path,monkeypatch,neighborhood):
    from PIL import ImageDraw
    values=[];draw_text=ImageDraw.ImageDraw.text
    def capture(self,xy,text,*args,**kwargs):
        values.append(text)
        return draw_text(self,xy,text,*args,**kwargs)
    monkeypatch.setattr(ImageDraw.ImageDraw,'text',capture)
    doc=document(); doc['neighborhood']=neighborhood
    doc['items'][0].update(code='99999',color='99999',size='G')
    doc['product']={'id':'scanned','code':'47347','size':'1','color':'156114','value_cents':10990}
    image=LabelRenderer().render(OnlineDocument(doc))
    assert image.width==384
    assert 'CÓDIGO: 47347' in values
    assert any('TAMANHO: 1' in value and 'COR: 156114' in value for value in values)
    assert values.index('CÓDIGO: 47347') < values.index(doc['order_name'])
    assert not any('10990' in value or '99999' in value or value=='None' for value in values)


def test_neighborhood_update_and_options_above_search_buttons(tmp_path):
    import customtkinter as ctk
    from src.main import create_controller
    from src.presentation.views.dashboard import DashboardApp
    controller,renderer=create_controller(tmp_path)
    app=DashboardApp(controller,renderer,tmp_path);app.withdraw()
    try:
        app.cloud.token='test-token';app.scan_code.set('7900333550780')
        doc=document();doc.update(neighborhood='',checked_count=0,total_count=2)
        data={'id':'v1','verification_id':doc['verification_id'],'status':'ready','document':doc}
        app.online_loaded(data)
        assert app.online_image is not None
        siblings=app.scan_entry.master.winfo_children()
        flag_positions=[i for i,child in enumerate(siblings) if isinstance(child,ctk.CTkCheckBox)]
        search_row=next(i for i,child in enumerate(siblings) if any(isinstance(button,ctk.CTkButton) and button.cget('text')=='Buscar etiqueta' for button in child.winfo_children()))
        assert len(flag_positions)==4 and max(flag_positions)<search_row
        calls=[]
        def request(path,method='GET',body=None):
            calls.append((path,method,body))
            return {**data,'document':{**doc,'neighborhood':body['neighborhood']}}
        app.cloud.request=request
        app.run_task=lambda function,callback=None,**kwargs: callback(function())
        app.online_fields['customer_name'].set('NOME IMPRESSO')
        app.online_fields['neighborhood'].set('  CENTRO  ')
        app.online_update_neighborhood()
        assert calls==[('/printing/verifications/v1/neighborhood','PATCH',{'neighborhood':'CENTRO'})]
        assert app.online_data['document']['neighborhood']=='CENTRO'
        assert app.online_fields['neighborhood'].get()=='CENTRO'
        assert app.online_fields['customer_name'].get()=='NOME IMPRESSO'
        app.online_fields['neighborhood'].set('');app.online_update_neighborhood()
        assert app.online_data['document']['neighborhood']=='' and app.online_image is not None
    finally:
        app.pause_online();app.executor.shutdown(wait=True);app.destroy()


def test_print_request_can_allow_checked_unit_and_empty_neighborhood(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db');calls=[];printed=[]
    def request(path,method='GET',body=None):
        calls.append(body)
        if path.endswith('/prints'):
            return {'status':'prepared','print_id':'repeat','document':document()}
        return {}
    controller=SimpleNamespace(store=store,transport=object(),selected=SimpleNamespace(transport='mock'),
        print=lambda label,mode: printed.append(label.data) or PrintReceipt('simulated','OK'))
    online=OnlinePrinting(controller,SimpleNamespace(request=request))
    online.print('v1',allow_reprint=True,presentation={'neighborhood':''})
    assert calls[0]['allow_reprint'] is True and calls[0]['reprint'] is False
    assert printed[0]['neighborhood']==''


@pytest.mark.parametrize('mode',['all','checked','latest'])
def test_receipt_prints_installments_with_exact_total_and_default_three(monkeypatch,mode):
    from PIL import ImageDraw
    values=[]; draw_text=ImageDraw.ImageDraw.text
    def capture(self,xy,text,*args,**kwargs):
        values.append(text)
        return draw_text(self,xy,text,*args,**kwargs)
    monkeypatch.setattr(ImageDraw.ImageDraw,'text',capture)
    doc=document('order',1);doc['items'][0]['sale_price_cents']=25055;doc['receipt_mode']=mode
    LabelRenderer().render(OnlineDocument(doc))
    assert values.index('VALOR TOTAL') < values.index('VALOR PARCELA')
    assert 'R$ 250,55' in values
    assert ['1X R$ 83,52','2X R$ 83,52','3X R$ 83,51'] == [v for v in values if 'X R$' in v]
    if mode=='checked': assert 'PEÇAS BIPADAS' in values
    if mode=='latest': assert 'ÚLTIMAS PEÇAS BIPADAS' in values


def test_installment_distribution_and_validation():
    from src.application.services.online_rendering import installment_values
    for total,count in [(25055,3),(0,3),(1,3),(100,1),(78444,7)]:
        values=installment_values(total,count)
        assert sum(values)==total and len(values)==count and max(values)-min(values)<=1
    for value in [0,-1,1.5,'3',True,361]:
        doc=document('order',1);doc['installments']=value
        with pytest.raises(ValueError,match='Parcelamento'): OnlineDocument(doc).validate()


def test_receipt_service_retries_same_request_and_sends_positive_limit(tmp_path):
    store=SQLiteStore(tmp_path/'jobs.db');calls=[];fail=[True]
    def request(path,method='GET',body=None):
        calls.append((path,method,body.copy()))
        if fail[0]: raise ValueError('offline')
        return {'status':'ready','document':document('order',5)}
    online=OnlinePrinting(SimpleNamespace(store=store),SimpleNamespace(request=request))
    with pytest.raises(ValueError): online.receipt('v1','latest',5)
    fail[0]=False;online.receipt('v1','latest',5)
    assert calls[0]==calls[1] and calls[0][2]['limit']==5
    online.receipt('v1','checked')
    assert 'limit' not in calls[-1][2]
    online.update_installments('v1',4)
    assert calls[-1]==('/printing/verifications/v1/installments','PATCH',{'installments':4})


def test_checked_receipt_controls_and_installment_update_preserve_headings(tmp_path):
    import customtkinter as ctk
    from src.main import create_controller
    from src.presentation.views.dashboard import DashboardApp
    controller,renderer=create_controller(tmp_path)
    app=DashboardApp(controller,renderer,tmp_path);app.withdraw()
    try:
        app.cloud.token='test-token';app.scan_code.set('7900333550780')
        doc=document('order',10);doc.update(installments=3,checked_count=10,total_count=10)
        data={'id':'v1','status':'ready','document':doc}
        app.online_loaded(data)
        texts=[]
        def visit(widget):
            if isinstance(widget,ctk.CTkButton): texts.append(widget.cget('text'))
            for child in widget.winfo_children(): visit(child)
        visit(app.online_result_panel)
        assert 'Imprimir bipados' in texts and 'Imprimir bipados últimos' in texts
        calls=[];printed=[]
        def request(path,method='GET',body=None):
            calls.append((path,method,body))
            if path.endswith('/installments'):
                return {**data,'document':{**doc,'installments':body['installments']}}
            count=body.get('limit') or 10
            receipt={**doc,'installments':4,'receipt_mode':body['mode'],'items':doc['items'][:count]}
            return {'id':'v2','status':'ready','document':receipt}
        app.cloud.request=request
        app.run_task=lambda function,callback=None,**kwargs: callback(function())
        app.online_print=lambda *args,**kwargs: printed.append(app.online_document().data)
        app.online_fields['customer_name'].set('NOME NO PAPEL')
        app.online_installments.set('4');app.online_update_installments()
        assert app.online_data['document']['installments']==4
        assert app.online_fields['customer_name'].get()=='NOME NO PAPEL'
        app.checked_limit.set('5');app.online_receipt('latest')
        assert calls[-1][0]=='/printing/verifications/v1/receipts'
        assert calls[-1][2]['limit']==5 and len(printed[-1]['items'])==5
        assert printed[-1]['customer_name']=='NOME NO PAPEL' and printed[-1]['installments']==4
        before=len(calls)
        for value in ['0','-1','1.5']:
            app.checked_limit.set(value);app.online_receipt('latest')
        assert len(calls)==before
        app.checked_limit.set('');app.online_receipt('latest')
        assert 'limit' not in calls[-1][2] and len(printed[-1]['items'])==10
    finally:
        app.pause_online();app.executor.shutdown(wait=True);app.destroy()
