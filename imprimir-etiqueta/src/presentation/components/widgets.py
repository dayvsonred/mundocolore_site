import customtkinter as ctk

INK = '#182235'
MUTED = '#68758A'
BLUE = '#2563EB'
BORDER = '#E2E7EF'
BG = '#F5F7FB'
GREEN = '#168254'
RED = '#C33142'
AMBER = '#9C6815'


def heading(parent, text, size=18):
    return ctk.CTkLabel(parent, text=text, font=('Segoe UI', size, 'bold'), text_color=INK, anchor='w')


def note(parent, text, **kwargs):
    return ctk.CTkLabel(parent, text=text, font=('Segoe UI', 12), text_color=MUTED, anchor='w', **kwargs)


def button(parent, text, command, primary=False, **kwargs):
    return ctk.CTkButton(parent, text=text, command=command, height=36, corner_radius=7,
                        fg_color=BLUE if primary else '#EEF2F8', hover_color='#1D4ED8' if primary else '#E1E7F0',
                        text_color='white' if primary else INK, font=('Segoe UI', 12, 'bold'), **kwargs)


def card(parent, **kwargs):
    return ctk.CTkFrame(parent, fg_color='white', border_color=BORDER, border_width=1, corner_radius=10, **kwargs)
