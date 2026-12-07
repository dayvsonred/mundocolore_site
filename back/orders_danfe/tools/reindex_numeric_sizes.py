"""Repair only derived variant lookup keys; original fiscal/business data stay intact."""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import subprocess

parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--apply',action='store_true')
parser.add_argument('--profile',default='mundocolore')
args=parser.parse_args()
def aws(service,*arguments):
    result=subprocess.run(['aws',service,*arguments,'--profile',args.profile,'--region','sa-east-1','--output','json'],capture_output=True,text=True)
    if result.returncode:raise RuntimeError(result.stderr)
    return json.loads(result.stdout or '{}')
assert aws('sts','get-caller-identity')['Account']=='261955339827','Wrong AWS account'
value=lambda row,name:row.get(name,{}).get('S','')
def numeric(s):
    s=' '.join(s.split()).upper()
    return (s.lstrip('0') or '0') if re.fullmatch('[0-9]+',s) else s
def size_key(s):
    s=' '.join(s.split()).upper()
    if s in ('','NULL','NULO','NONE','X') or re.fullmatch(r'0+(?:[.,]0+)?',s):return 'U'
    return numeric(s)
changes=[];counts={}
for table in ('mundocolore-danfe','mundocolore-orders-manual'):
    cursor=None;scanned=0
    while True:
        arguments=['scan','--table-name',table,'--filter-expression','entity_type = :invoice OR entity_type = :manual',
            '--expression-attribute-values',json.dumps({':invoice':{'S':'invoice_item'},':manual':{'S':'manual_item'}}),
            '--projection-expression','pk,sk,entity_type,code,#sz,color,collection_key,g3pk,variant',
            '--expression-attribute-names',json.dumps({'#sz':'size'}),'--consistent-read','--no-paginate']
        if cursor:arguments+=['--exclusive-start-key',json.dumps(cursor)]
        page=aws('dynamodb',*arguments)
        for row in page.get('Items',[]):
            scanned+=1;old=value(row,'g3pk')
            if not old:continue
            collection=value(row,'collection_key');assert old.startswith('VARIANT#'+collection+'#'),'Unexpected collection key'
            variant='#'.join([' '.join(value(row,'code').split()).upper(),size_key(value(row,'size')),numeric(value(row,'color'))])
            new='VARIANT#'+collection+'#'+variant
            if old!=new or ('variant' in row and value(row,'variant')!=variant):
                changes.append({'table':table,'row':row,'new_key':new,'new_variant':variant})
        cursor=page.get('LastEvaluatedKey')
        if not cursor:break
    counts[table]={'items_scanned':scanned,'repairs':sum(c['table']==table for c in changes)}
backup=Path(__file__).resolve().parents[3]/'tmp'/('numeric-sizes-'+datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%S%fZ')+'.json')
backup.parent.mkdir(parents=True,exist_ok=True)
backup.write_text(json.dumps(changes,ensure_ascii=False,indent=2),encoding='utf-8')
if args.apply:
    for change in changes:
        row=change['row']
        values={':old':row['g3pk'],':new':{'S':change['new_key']},':sz':row['size'],':code':row['code'],':color':row['color'],':zero':{'N':'0'},':one':{'N':'1'}}
        update='SET g3pk = :new, #rev = if_not_exists(#rev, :zero) + :one'
        if 'variant' in row:update+=', variant = :variant';values[':variant']={'S':change['new_variant']}
        aws('dynamodb','update-item','--table-name',change['table'],'--key',json.dumps({k:row[k] for k in ('pk','sk')}),
            '--update-expression',update,'--condition-expression','g3pk = :old AND #sz = :sz AND #code = :code AND #color = :color',
            '--expression-attribute-names',json.dumps({'#rev':'revision','#sz':'size','#code':'code','#color':'color'}),
            '--expression-attribute-values',json.dumps(values))
print(json.dumps({'mode':'apply' if args.apply else 'preview','tables':counts,'backup':str(backup)},ensure_ascii=True),flush=True)
