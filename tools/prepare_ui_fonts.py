"""Generate private UI font assets from the three Google Fonts download folders."""

from hashlib import sha256
import json
from pathlib import Path
import shutil
import sys

from fontTools import subset
from fontTools.otlLib.builder import buildStatTable
from fontTools.ttLib.tables import otTables


ROOT = Path(__file__).resolve().parents[1]
TARGET = ROOT / 'internal' / 'chrome' / 'fonts'
MANIFEST = ROOT / 'references' / 'repository-exceptions.json'


def chinese():
    points = set(range(0x3000, 0x3040)) | set(range(0xFF01, 0xFFEF))
    for lead in range(0xB0, 0xF8):
        for trail in range(0xA1, 0xFF):
            points.update(map(ord, bytes((lead, trail)).decode('gb2312', 'ignore')))
    for source in (ROOT / 'internal' / 'i18n').glob('en_*.go'):
        points.update(ord(char) for char in source.read_text(encoding='utf-8') if ord(char) >= 0x3000)
    return points


WEIGHTS = {'Regular': 400, 'Medium': 500, 'SemiBold': 600}


def ensure_stat_weight(font, weight_name):
    # Verify the source face before repairing metadata. Never relabel a
    # Regular outline as SemiBold, or treat a variable font as a static face.
    face = font['name'].getDebugName(6)
    if 'fvar' in font or not face or face.split('-')[-1] != weight_name:
        raise ValueError(f'Expected a static {weight_name} face, got {face}')
    if 'OS/2' not in font:
        raise ValueError(f'{face} lacks the OS/2 metrics table')
    weight_value = WEIGHTS[weight_name]
    font['OS/2'].usWeightClass = weight_value
    if 'STAT' not in font or not font['STAT'].table.DesignAxisRecord:
        buildStatTable(font, [dict(tag='wght', name='Weight')])
    stat = font['STAT'].table
    axes = stat.DesignAxisRecord.Axis
    wght_index = next((i for i, axis in enumerate(axes) if axis.AxisTag == 'wght'), None)
    if wght_index is None:
        axis = otTables.AxisRecord()
        axis.AxisTag = 'wght'
        axis.AxisNameID = font['name'].addName('Weight')
        axis.AxisOrdering = wght_index = len(axes)
        axes.append(axis)
        stat.DesignAxisCount = len(axes)
    if stat.AxisValueArray is None:
        stat.AxisValueArray = otTables.AxisValueArray()
        stat.AxisValueArray.AxisValue = []
    values = stat.AxisValueArray.AxisValue
    weights = [v for v in values if getattr(v, 'AxisIndex', None) == wght_index]
    for value in values:
        for record in getattr(value, 'AxisValueRecord', ()):
            if record.AxisIndex == wght_index:
                record.Value = weight_value
    if len(weights) == 1 and getattr(weights[0], 'NominalValue', getattr(weights[0], 'Value', None)) == weight_value:
        return
    values[:] = [v for v in values if v not in weights]
    av = otTables.AxisValue()
    av.Format = 1
    av.AxisIndex = wght_index
    av.Flags = 2 if weight_value == 400.0 else 0
    av.ValueNameID = font['name'].addName(weight_name)
    av.Value = weight_value
    insert_at = next((i for i, existing in enumerate(values) if getattr(existing, 'AxisIndex', 999) > wght_index), len(values))
    values.insert(insert_at, av)
    stat.AxisValueCount = len(values)


def prepare(downloads):
    manifest = json.loads(MANIFEST.read_text(encoding='utf-8'))
    entries = [entry for entry in manifest['binaries'] if not entry['path'].startswith(('resources/fonts/', 'internal/chrome/fonts/'))]
    TARGET.mkdir(exist_ok=True)
    digits = set(range(48, 58))
    for folder, face, points in [
        ('Google_Sans_Code', 'GoogleSansCode', digits),
        ('Google_Sans', 'GoogleSans', (set(range(32, 0x250)) | set(range(0x2000, 0x2070))) - digits),
        ('Noto_Sans_SC', 'NotoSansSC', chinese()),
    ]:
        shutil.copyfile(downloads / folder / 'OFL.txt', TARGET / (face + '-OFL.txt'))
        for weight in WEIGHTS:
            source = downloads / folder / 'static' / f'{face}-{weight}.ttf'
            dest = TARGET / source.name
            options = subset.Options()
            options.name_IDs += [13, 14]
            options.recalc_timestamp = False
            font = subset.load_font(str(source), options)
            sub = subset.Subsetter(options)
            sub.populate(unicodes=points)
            sub.subset(font)
            ensure_stat_weight(font, weight)
            subset.save_font(font, str(dest), options)
            font.close()
            entries.append(dict(path=dest.relative_to(ROOT).as_posix(),
                                reason=f'Private UI subset of {source.name}, original SHA-256 {sha256(source.read_bytes()).hexdigest()}',
                                source=f'https://fonts.google.com/specimen/{folder.replace("_", "+")}',
                                license='OFL-1.1', bytes=dest.stat().st_size, sha256=sha256(dest.read_bytes()).hexdigest()))
    manifest['binaries'] = entries
    MANIFEST.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + '\n', encoding='utf-8', newline='\n')


if __name__ == '__main__':
    prepare(Path(sys.argv[1]))
