"""Authenticated API access; persistent credentials are encrypted for this Windows user."""
import json
import os
from pathlib import Path
from urllib.request import Request, urlopen
from urllib.parse import urlencode
from urllib.error import HTTPError, URLError


class CloudError(ValueError):
    pass


class MundoColoreClient:
    def __init__(self, directory):
        self.base = os.environ.get('MUNDOCOLORE_API_URL', 'https://b8i4etrh23.execute-api.sa-east-1.amazonaws.com/prod').rstrip('/')
        self.path = Path(directory) / 'mundocolore-auth.bin'
        self.token = ''; self.email = ''; self.password = ''; self.remember = False

    def _request(self, path, method='GET', body=None, *, login=False):
        headers = {'Accept': 'application/json'}
        if login:
            headers.update({'Authorization': 'Basic QVBJX05BTUVfQUNDRVNTOkFQSV9TRUNSRVRfQUNDRVNT', 'Content-Type': 'application/x-www-form-urlencoded'})
            data = urlencode(body).encode()
        else:
            headers.update({'Authorization': 'Bearer ' + self.token, 'Content-Type': 'application/json'})
            data = None if body is None else json.dumps(body).encode('utf-8')
        try:
            with urlopen(Request(self.base + path, data=data, headers=headers, method=method), timeout=35) as response:
                return json.loads(response.read().decode('utf-8'))
        except HTTPError as exc:
            if exc.code == 401:
                raise CloudError('Sessão expirada. Entre novamente.') from None
            try:
                payload = json.loads(exc.read().decode('utf-8'))
                message = payload.get('message') or payload.get('error')
            except (ValueError, UnicodeError):
                message = None
            raise CloudError(message or f'Não foi possível concluir a operação ({exc.code}).') from None
        except (URLError, TimeoutError, ConnectionError):
            raise CloudError('Não foi possível conectar ao Mundo Colore. Verifique a internet e tente novamente.') from None

    def request(self, path, method='GET', body=None):
        try:
            return self._request(path, method, body)
        except CloudError as exc:
            if str(exc).startswith('Sessão expirada') and self.remember and self.path.exists():
                import win32crypt
                saved=json.loads(win32crypt.CryptUnprotectData(self.path.read_bytes(),None,None,None,0)[1])
                self.login(saved['email'],saved['password'],True)
                return self._request(path,method,body)
            raise

    def login(self, email, password, remember=True):
        self.token = ''; self.email = email.strip(); self.password = password
        response = self._request('/login', 'POST', {'grant_type': 'password', 'username': self.email, 'password': password}, login=True)
        self.token = response.get('token') or response.get('access_token') or ''
        if not self.token or not self._request('/users/admin/check').get('is_admin'):
            self.token = ''; raise CloudError('Acesso restrito a um administrador ativo.')
        self.remember = bool(remember)
        if remember:
            import win32crypt
            encrypted = win32crypt.CryptProtectData(json.dumps({'token': self.token, 'email': self.email, 'password': password}).encode(), 'Mundo Colore Etiquetas', None, None, None, 0)
            temp = self.path.with_suffix('.tmp'); temp.write_bytes(encrypted); temp.replace(self.path)
        else:
            self.path.unlink(missing_ok=True); self.password = ''
        return self.email

    def restore(self):
        if not self.path.exists(): return ''
        try:
            import win32crypt
            saved = json.loads(win32crypt.CryptUnprotectData(self.path.read_bytes(), None, None, None, 0)[1])
        except Exception:
            raise CloudError('Não foi possível abrir o login salvo neste usuário do Windows. Entre novamente.') from None
        self.token = saved.get('token', ''); self.email = saved.get('email', ''); self.remember = True
        try:
            if self.token and self._request('/users/admin/check').get('is_admin'): return self.email
        except CloudError:
            pass
        return self.login(self.email, saved.get('password', ''), True)

    def logout(self):
        self.token = ''; self.email = ''; self.password = ''; self.remember = False
        self.path.unlink(missing_ok=True)
