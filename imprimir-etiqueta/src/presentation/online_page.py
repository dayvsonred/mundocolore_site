import tkinter as tk
from datetime import datetime
import customtkinter as ctk
from tkinter import filedialog
from PIL import Image
from src.infrastructure.mundocolore import MundoColoreClient
from src.application.services.online_printing import OnlinePrinting, PRESENTATION_FIELDS, presentation_values
from src.domain.entities.online_document import OnlineDocument
from src.presentation.components.widgets import button, card, heading, note


class OnlinePageMixin:
    def init_online(self):
        self.cloud = MundoColoreClient(self.data_dir)
        self.online = OnlinePrinting(self.controller, self.cloud)
        self.online_data = None; self.online_image = None; self.last_online_item = ''
        self.last_online_status = ''; self.online_code = ''; self.online_generation = 0
        self.scan_timer = None; self.online_preview_timer = None; self.edit_verification = None
        self.online_fields = {key: tk.StringVar() for key in PRESENTATION_FIELDS}
        self.online_installments = tk.StringVar(value='3')
        self.checked_limit = tk.StringVar(value='')
        self.online_installments.trace_add('write', self.schedule_online_preview)
        for variable in self.online_fields.values():
            variable.trace_add('write', self.schedule_online_preview)
        self.scan_code = tk.StringVar()
        self.found_code = tk.StringVar(value='Nenhum código localizado.')
        store = self.controller.store
        mode = store.setting('cloud_auto_mode', 'label' if store.setting('cloud_auto_print', False) else '')
        self.auto_search = tk.BooleanVar(value=store.setting('cloud_auto_search', False))
        self.auto_label = tk.BooleanVar(value=mode == 'label')
        self.auto_order = tk.BooleanVar(value=mode == 'order')
        self.allow_reprint = tk.BooleanVar(value=store.setting('cloud_allow_reprint', False))
        self.scan_code.trace_add('write', self.online_code_changed)

    def cancel_online_timer(self, name):
        timer = getattr(self, name)
        if timer is not None:
            self.after_cancel(timer)
            setattr(self, name, None)

    def pause_online(self):
        self.cancel_online_timer('scan_timer')
        self.cancel_online_timer('online_preview_timer')
        self.online_generation += 1

    def online_kind(self):
        return 'order' if self.auto_order.get() else 'label'

    def online_mode_changed(self, kind):
        if kind == 'label' and self.auto_label.get(): self.auto_order.set(False)
        if kind == 'order' and self.auto_order.get(): self.auto_label.set(False)
        mode = 'label' if self.auto_label.get() else 'order' if self.auto_order.get() else ''
        self.controller.store.save_setting('cloud_auto_mode', mode)

    def online_search_changed(self):
        self.controller.store.save_setting('cloud_auto_search', self.auto_search.get())
        self.schedule_online_search()

    def online_code_changed(self, *_):
        self.online_generation += 1
        self.online_data = None; self.online_image = None; self.last_online_item = ''
        self.last_online_status = ''; self.edit_verification = None
        self.found_code.set('Aguardando busca do código informado.')
        self.cancel_online_timer('online_preview_timer')
        panel = getattr(self, 'online_result_panel', None)
        if panel is not None and panel.winfo_exists():
            for child in panel.winfo_children(): child.destroy()
        self.schedule_online_search()

    def schedule_online_search(self):
        self.cancel_online_timer('scan_timer')
        if self.auto_search.get() and len(self.scan_code.get().strip()) > 6:
            code = self.scan_code.get(); generation = self.online_generation
            self.scan_timer = self.after(4000, lambda: self.online_search_due(code, generation))

    def online_search_due(self, code, generation):
        self.scan_timer = None
        if (self.closing or self.current_page != 'Mundo Colore' or not self.cloud.token
                or not self.auto_search.get() or code != self.scan_code.get()
                or generation != self.online_generation or len(code.strip()) <= 6): return
        if self.busy:
            self.scan_timer = self.after(250, lambda: self.online_search_due(code, generation))
            return
        self.online_search(self.online_kind())

    def online_result_current(self, code, generation):
        return (not self.closing and self.current_page == 'Mundo Colore' and bool(self.cloud.token)
                and self.scan_code.get().strip() == code and self.online_generation == generation)

    def restore_online(self):
        if self.busy:
            self.after(400,self.restore_online);return
        self.run_task(self.cloud.restore, self.online_logged)

    def online_logged(self, _=None):
        self.show_page('Mundo Colore')
        if self.cloud.token and self.controller.store.cloud_rows():
            self.run_task(self.online.sync,self.online_synced)

    def build_online(self):
        panel = card(self.content); panel.grid(row=0,column=0,sticky='ew',padx=4,pady=6)
        if not self.cloud.token:
            heading(panel,'Entrar no Mundo Colore',22).pack(anchor='w',padx=20,pady=16)
            self.login_email = tk.StringVar(value=self.cloud.email)
            self.login_password = tk.StringVar()
            self.login_remember = tk.BooleanVar(value=True)
            for label, variable, hidden in [('E-mail',self.login_email,False),('Senha',self.login_password,True)]:
                note(panel,label).pack(anchor='w',padx=20,pady=(8,2))
                entry=ctk.CTkEntry(panel,textvariable=variable,show='*' if hidden else '',height=38)
                entry.pack(fill='x',padx=20);entry.bind('<Return>',lambda _: self.online_login())
            ctk.CTkCheckBox(panel,text='Manter conectado neste usuário do Windows',variable=self.login_remember).pack(anchor='w',padx=20,pady=16)
            button(panel,'Entrar',self.online_login,True).pack(fill='x',padx=20,pady=(0,20))
            return
        heading(panel,'Buscar etiqueta no Mundo Colore',22).pack(anchor='w',padx=20,pady=(16,4))
        note(panel,self.cloud.email).pack(anchor='w',padx=20)
        button(panel,'Sair / trocar usuário',self.online_logout).pack(anchor='e',padx=20,pady=4)
        self.scan_entry=ctk.CTkEntry(panel,textvariable=self.scan_code,placeholder_text='Código de barras da roupa',height=42)
        self.scan_entry.pack(fill='x',padx=20,pady=10)
        self.scan_entry.bind('<Return>',lambda _: self.online_search(self.online_kind()))
        ctk.CTkLabel(panel,textvariable=self.found_code,anchor='w').pack(fill='x',padx=20,pady=(0,8))
        ctk.CTkCheckBox(panel,text='Buscar automaticamente: mais de 6 caracteres e 4 segundos sem digitar',
            variable=self.auto_search,command=self.online_search_changed).pack(anchor='w',padx=20,pady=8)
        ctk.CTkCheckBox(panel,text='Imprimir etiqueta automaticamente',variable=self.auto_label,
            command=lambda:self.online_mode_changed('label')).pack(anchor='w',padx=20,pady=10)
        ctk.CTkCheckBox(panel,text='Imprimir pedido completo automaticamente',variable=self.auto_order,
            command=lambda:self.online_mode_changed('order')).pack(anchor='w',padx=20,pady=(0,14))
        ctk.CTkCheckBox(panel,text='Reimprimir bipada (quando não houver unidade pendente)',variable=self.allow_reprint,
            command=lambda:self.controller.store.save_setting('cloud_allow_reprint',self.allow_reprint.get())).pack(anchor='w',padx=20,pady=(0,14))
        row=ctk.CTkFrame(panel,fg_color='transparent');row.pack(fill='x',padx=20,pady=(0,12))
        button(row,'Buscar etiqueta',lambda:self.online_search('label'),True).pack(side='left',padx=(0,8))
        button(row,'Buscar pedido completo',lambda:self.online_search('order')).pack(side='left')
        button(panel,'Sincronizar confirmações pendentes',lambda:self.run_task(self.online.sync,self.online_synced)).pack(fill='x',padx=20,pady=(0,12))
        self.online_result_panel = ctk.CTkFrame(panel,fg_color='transparent')
        self.online_result_panel.pack(fill='x')
        self.build_online_result(self.online_result_panel)

    def render_online_result(self):
        # Keep the scanner entry alive, including its caret, while the request runs.
        panel = getattr(self, 'online_result_panel', None)
        if panel is None or not panel.winfo_exists():
            self.show_page('Mundo Colore')
            return
        for child in panel.winfo_children(): child.destroy()
        self.build_online_result(panel)

    def build_online_result(self, panel):
        data=self.online_data
        if not data: return
        note(panel,'Verificação: '+data.get('verification_id','')).pack(anchor='w',padx=20,pady=6)
        if data['status']=='needs_selection':
            values=[f"{i+1}. {c['customer_name']} · {c['neighborhood'] or 'SEM BAIRRO'} · {c['order_name']}" for i,c in enumerate(data.get('candidates',[]))]
            if values:
                self.candidate_choice=tk.StringVar(value=values[0])
                ctk.CTkOptionMenu(panel,values=values,variable=self.candidate_choice).pack(fill='x',padx=20,pady=8)
                button(panel,'Selecionar cliente e pedido',self.online_select,True).pack(fill='x',padx=20,pady=8)
            return
        if data['status']!='ready':
            note(panel,data.get('message') or 'Nenhum pedido encontrado para este código.').pack(anchor='w',padx=20,pady=12);return
        doc=data['document']
        button(panel,'Atualizar valores do pedido',self.online_refresh_order).pack(fill='x',padx=20,pady=6)
        note(panel,'Após salvar Valor planilha no site, atualize os valores e confira a nova prévia antes de imprimir.',wraplength=700).pack(anchor='w',padx=20,pady=6)
        if self.edit_verification != data['id']:
            self.edit_verification = data['id']
            for key,variable in self.online_fields.items(): variable.set(doc.get(key) or '')
            self.online_installments.set(str(doc.get('installments') or 3))
        heading(panel,'Configuração da impressão',18).pack(anchor='w',padx=20,pady=(12,6))
        for title,key in [('Cliente','customer_name'),('Bairro','neighborhood'),('Pedido','order_name')]:
            note(panel,title).pack(anchor='w',padx=20,pady=(6,2))
            field_row=ctk.CTkFrame(panel,fg_color='transparent');field_row.pack(fill='x',padx=20)
            ctk.CTkEntry(field_row,textvariable=self.online_fields[key],height=36).pack(side='left',fill='x',expand=True)
            if key == 'neighborhood':
                button(field_row,'Atualizar',self.online_update_neighborhood).pack(side='left',padx=(8,0))
        note(panel,'Parcelamento').pack(anchor='w',padx=20,pady=(6,2))
        parcel_row=ctk.CTkFrame(panel,fg_color='transparent');parcel_row.pack(fill='x',padx=20)
        ctk.CTkEntry(parcel_row,textvariable=self.online_installments,height=36).pack(side='left',fill='x',expand=True)
        button(parcel_row,'Atualizar',self.online_update_installments).pack(side='left',padx=(8,0))
        note(panel,'Bairro é opcional. Atualize o parcelamento para salvar neste pedido do cliente. Sem configuração, serão 3 parcelas.',wraplength=700).pack(anchor='w',padx=20,pady=8)
        for title,key in [('Código de barras','barcode'),('Link do QR Code','qr_content')]:
            note(panel,f'{title}: {doc[key]}',wraplength=700,justify='left').pack(anchor='w',padx=20,pady=3)
        note(panel,f"Conferência: {doc['checked_count']} de {doc['total_count']} unidades bipadas").pack(anchor='w',padx=20,pady=8)
        if doc['kind']=='label': button(panel,'Imprimir etiqueta',self.online_print,True).pack(fill='x',padx=20,pady=6)
        button(panel,'Imprimir pedido completo',lambda:self.online_receipt('all'),doc['kind']=='order').pack(fill='x',padx=20,pady=6)
        button(panel,'Imprimir bipados',lambda:self.online_receipt('checked')).pack(fill='x',padx=20,pady=6)
        note(panel,'Quantidade dos últimos bipados (vazio = todos)').pack(anchor='w',padx=20,pady=(6,2))
        ctk.CTkEntry(panel,textvariable=self.checked_limit,height=36,placeholder_text='Ex.: 5').pack(fill='x',padx=20)
        button(panel,'Imprimir bipados últimos',lambda:self.online_receipt('latest')).pack(fill='x',padx=20,pady=6)
        self.online_reprint_button = button(panel,'Reimprimir com os campos atuais',lambda:self.online_print(reprint=True))
        self.online_reprint_button.pack(fill='x',padx=20,pady=6)
        if not self.last_online_status: self.online_reprint_button.configure(state='disabled')
        button(panel,'Exportar prévia PNG',self.online_export).pack(fill='x',padx=20,pady=6)
        self.online_preview_error = tk.StringVar()
        ctk.CTkLabel(panel,textvariable=self.online_preview_error,text_color='#B42318',wraplength=700).pack(fill='x',padx=20)
        self.online_preview_widget=ctk.CTkLabel(panel,text='')
        self.online_preview_widget.pack(padx=20,pady=16)
        self.refresh_online_preview()

    def schedule_online_preview(self, *_):
        self.cancel_online_timer('online_preview_timer')
        self.online_preview_timer = self.after(180,self.refresh_online_preview)

    def online_document(self):
        doc = dict(self.online_data['document'])
        try: count = int(self.online_installments.get().strip() or '3')
        except ValueError: raise ValueError('Parcelamento deve ser um inteiro entre 1 e 360.') from None
        if not 1 <= count <= 360: raise ValueError('Parcelamento deve ser um inteiro entre 1 e 360.')
        if count != (doc.get('installments') or 3): raise ValueError('Clique em Atualizar para usar o parcelamento informado.')
        doc.update(presentation_values({key:variable.get() for key,variable in self.online_fields.items()}))
        doc['printed_at'] = datetime.now().astimezone().isoformat(timespec='seconds')
        return OnlineDocument(doc)

    def refresh_online_preview(self):
        self.cancel_online_timer('online_preview_timer')
        if self.current_page != 'Mundo Colore' or not self.online_data or self.online_data['status'] != 'ready': return
        try:
            document = self.online_document(); document.validate()
            image=self.renderer.render(document);self.online_image=image
            scale=.75;size=(round(image.width*scale),round(image.height*scale))
            self.cloud_preview=ctk.CTkImage(light_image=image.convert('RGB').resize(size,Image.Resampling.NEAREST),size=size)
            self.online_preview_widget.configure(image=self.cloud_preview,text='')
            self.online_preview_error.set('')
        except ValueError as exc:
            self.online_image=None
            self.online_preview_widget.configure(image=None,text='Prévia indisponível: confira os campos.')
            self.online_preview_error.set(str(exc))

    def online_login(self):
        if self.busy:return
        email,password,remember=self.login_email.get(),self.login_password.get(),self.login_remember.get()
        self.run_task(lambda:self.cloud.login(email,password,remember),self.online_logged)

    def online_logout(self):
        if self.busy:return
        self.pause_online()
        self.cloud.logout();self.online_data=None;self.last_online_item='';self.last_online_status=''
        self.scan_code.set('');self.found_code.set('Nenhum código localizado.');self.show_page('Mundo Colore')

    def online_search(self,kind):
        if self.busy:return
        self.cancel_online_timer('scan_timer')
        code=self.scan_code.get().strip()
        if not code:self.notify('Informe o código de barras.',True);return
        self.online_generation += 1; generation=self.online_generation
        self.online_code=code;self.edit_verification=None
        self.online_data=None;self.online_image=None;self.last_online_item='';self.last_online_status=''
        self.found_code.set('Buscando código: '+code)
        self.render_online_result()
        self.scan_entry.focus_set()
        def loaded(data):
            if self.online_result_current(code,generation): self.online_loaded(data,True)
        self.run_task(lambda:self.online.lookup(code,kind),loaded)

    def online_loaded(self,data,auto=False):
        self.online_data=data;self.render_online_result()
        if data['status']=='ready':
            self.online_code = data['document']['barcode']
            self.found_code.set('Código localizado: '+self.online_code)
            self.notify('Pedido localizado. Confira a prévia.')
            if auto:
                self.scan_entry.focus_set();self.scan_entry.select_range(0,'end')
            kind=data['document']['kind']
            enabled=self.auto_label.get() if kind=='label' else self.auto_order.get()
            if auto and enabled and kind==self.online_kind(): self.online_print()
        elif data['status']=='needs_selection':
            self.found_code.set('Código localizado: '+self.online_code+' — selecione o cliente e o pedido.')
            self.notify('Selecione o cliente e o pedido antes de imprimir.')
        else:
            self.found_code.set('Código não localizado: '+self.online_code)
            self.notify(data.get('message') or 'Nenhum pedido encontrado.',True)

    def online_select(self):
        if self.busy:return
        index=int(self.candidate_choice.get().split('.',1)[0])-1
        candidate=self.online_data['candidates'][index];vid=self.online_data['id']
        code=self.online_code;generation=self.online_generation
        def loaded(data):
            if self.online_result_current(code,generation): self.online_loaded(data,True)
        self.run_task(lambda:self.online.select(vid,candidate),loaded)

    def online_update_neighborhood(self):
        if self.busy or not self.online_data or self.online_data['status'] != 'ready': return
        vid=self.online_data['id'];value=self.online_fields['neighborhood'].get()
        code=self.online_code;generation=self.online_generation
        def updated(data):
            if self.online_result_current(code,generation):
                # Preserve unsaved edits to the other printed headings.
                self.online_fields['neighborhood'].set(data['document'].get('neighborhood') or '')
                self.online_loaded(data)
                self.notify('Bairro atualizado no cadastro e no documento do pedido.')
        self.run_task(lambda:self.online.update_neighborhood(vid,value),updated)

    def online_refresh_order(self):
        if self.busy or not self.online_data or self.online_data['status'] != 'ready': return
        vid=self.online_data['id'];code=self.online_code;generation=self.online_generation
        def loaded(data):
            if self.online_result_current(code,generation):
                self.last_online_item='';self.last_online_status='';self.edit_verification=None
                self.online_loaded(data)
                self.notify('Valores atualizados com as opções salvas no site. Confira a prévia antes de imprimir.')
        self.run_task(lambda:self.online.refresh_order(vid),loaded)

    def online_update_installments(self):
        if self.busy or not self.online_data or self.online_data['status']!='ready': return
        try:
            value = int(self.online_installments.get().strip() or '3')
            if not 1 <= value <= 360: raise ValueError()
        except ValueError:
            self.notify('Parcelamento deve ser um inteiro entre 1 e 360.',True);return
        vid=self.online_data['id'];code=self.online_code;generation=self.online_generation
        def updated(data):
            if self.online_result_current(code,generation):
                self.online_installments.set(str(data['document'].get('installments') or 3))
                self.online_loaded(data)
                self.notify('Parcelamento atualizado para este cliente e pedido.')
        self.run_task(lambda:self.online.update_installments(vid,value),updated)

    def online_receipt(self,mode):
        if self.busy or not self.online_data or self.online_data['status']!='ready': return
        limit=None
        try:
            self.online_document().validate()
            if mode=='latest' and self.checked_limit.get().strip():
                try: limit=int(self.checked_limit.get().strip())
                except ValueError: raise ValueError('Informe uma quantidade inteira positiva.') from None
                if limit<=0 or limit>1000000000: raise ValueError('Informe uma quantidade inteira positiva.')
        except ValueError as exc:
            self.notify(str(exc),True);return
        vid=self.online_data['id'];code=self.online_code;generation=self.online_generation
        headings={key:variable.get() for key,variable in self.online_fields.items()}
        def loaded(data):
            if not self.online_result_current(code,generation): return
            self.last_online_item='';self.last_online_status=''
            self.online_loaded(data)
            for key,value in headings.items(): self.online_fields[key].set(value)
            self.refresh_online_preview()
            self.online_print()
        self.run_task(lambda:self.online.receipt(vid,mode,limit),loaded)

    def online_print(self,reprint=False):
        if self.busy or not self.online_data or self.online_data['status']!='ready':return
        if reprint and not self.last_online_status:return
        try:
            document=self.online_document();document.validate()
        except ValueError as exc:
            self.notify(str(exc),True);return
        vid=self.online_data['id'];item=self.last_online_item if reprint else ''
        presentation={key:document.data[key] for key in PRESENTATION_FIELDS}
        allow_reprint=self.allow_reprint.get()
        code=self.online_code;generation=self.online_generation
        def printed(result):
            if self.online_result_current(code,generation): self.online_printed(result)
            else:self.notify(result['message'])
        self.run_task(lambda:self.online.print(vid,reprint_item=item,presentation=presentation,allow_reprint=allow_reprint),printed)

    def online_printed(self,result):
        self.last_online_item=result['item_id'] if result['status'] in ('sent_spooler','sent_device') else ''
        self.last_online_status=result['status'] if result['status'] in ('sent_spooler','sent_device','simulated') else ''
        self.render_online_result()
        self.notify(result['message'])
        vid=self.online_data['id']
        code=self.online_code;generation=self.online_generation
        def refreshed(data):
            if self.online_result_current(code,generation):
                self.online_loaded(data);self.notify(result['message'])
        self.run_task(lambda:self.cloud.request('/printing/verifications/'+vid),refreshed)

    def online_synced(self,result):self.notify(result)

    def online_export(self):
        self.refresh_online_preview()
        if self.online_image is None:return
        target=filedialog.asksaveasfilename(defaultextension='.png',filetypes=[('PNG','*.png')])
        if target:self.online_image.save(target)
