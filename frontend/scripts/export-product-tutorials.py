"""Export actual browser recordings, captions and posters; no fabricated UI."""
from pathlib import Path
import argparse, json, shutil, subprocess

parser = argparse.ArgumentParser()
parser.add_argument('--input', default='/tmp/mad-dash-product-tutorials')
args = parser.parse_args()
source = Path(args.input).resolve()
root = Path(__file__).resolve().parents[2]
destination = root / 'docs/media/tutorials'
site = root / 'site/public/tutorials'
destination.mkdir(parents=True, exist_ok=True)
site.mkdir(parents=True, exist_ok=True)
recordings = {item['name']: item for item in json.loads((source/'recordings.json').read_text())}
speed = 1.25  # Expand reading time for the descriptive captions.

def duration(path):
    return float(subprocess.check_output(['ffprobe','-v','error','-show_entries','format=duration','-of','default=noprint_wrappers=1:nokey=1',str(path)], text=True).strip())

def timestamp(seconds):
    ms = max(0, round(seconds * 1000))
    return f'{ms//3600000:02}:{ms//60000%60:02}:{ms//1000%60:02}.{ms%1000:03}'

manifest = []
for name, parts, poster in [
    ('first-dashboard', ['first-dashboard'], 'first-dashboard.png'),
    ('customer-embed', ['customer-embed-center','customer-embed-portal'], 'customer-embed.png'),
]:
    selected = [recordings[item] for item in parts]
    inputs = [value for item in selected for value in ['-i', item['source']]]
    streams = ';'.join(f'[{i}:v]setpts={speed}*(PTS-STARTPTS),fps=25,format=yuv420p[v{i}]' for i in range(len(selected)))
    streams += ';'+''.join(f'[v{i}]' for i in range(len(selected)))+f'concat=n={len(selected)}:v=1:a=0[out]'
    video = destination/f'{name}.mp4'
    subprocess.run(['ffmpeg','-y','-hide_banner','-loglevel','error',*inputs,'-filter_complex',streams,'-map','[out]','-c:v','libx264','-preset','fast','-crf','22','-movflags','+faststart','-an',str(video)], check=True)
    offset = 0
    cues = []
    for item in selected:
        length = duration(item['source'])
        for index,cue in enumerate(item['cues']):
            end = item['cues'][index+1]['at'] if index+1 < len(item['cues']) else length
            cues.append({**cue, 'at': offset+cue['at']*speed, 'end': offset+end*speed})
        offset += length*speed
    for field,locale in [('pt','pt-BR'),('en','en')]:
        text = 'WEBVTT\n\n'+'\n\n'.join(f'{i+1}\n{timestamp(cue["at"])} --> {timestamp(cue["end"])}\n{cue[field]}' for i,cue in enumerate(cues))+'\n'
        (destination/f'{name}.{locale}.vtt').write_text(text)
    shutil.copy2(source/poster,destination/f'{name}.png')
    for exported in destination.glob(name+'.*'):
        shutil.copy2(exported,site/exported.name)
    manifest.append({'name':name,'durationSeconds':duration(video),'bytes':video.stat().st_size,'captions':['pt-BR','en'],'audio':False,'source':'Actual local Studio and downloaded customer-portal browser recordings; fictional data.'})
(destination/'manifest.json').write_text(json.dumps(manifest,indent=2)+'\n')
print(json.dumps(manifest,indent=2))
