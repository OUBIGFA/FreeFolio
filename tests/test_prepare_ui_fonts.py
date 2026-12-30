"""Run with the font preparation tool's fontTools dependency."""

from io import BytesIO
import unittest

from fontTools.ttLib import TTFont

from tools.prepare_ui_fonts import TARGET, ensure_stat_weight


class StaticWeightTests(unittest.TestCase):
    def test_semibold_metadata_repair_preserves_outlines(self):
        for fault in ('table', 'axis', 'values', 'weight_class', 'mismatch', 'duplicate'):
            with self.subTest(fault=fault), TTFont(TARGET / 'GoogleSans-SemiBold.ttf') as font:
                outlines = font.getTableData('glyf')
                stat = font['STAT'].table
                axes = stat.DesignAxisRecord.Axis
                index = next(i for i, axis in enumerate(axes) if axis.AxisTag == 'wght')
                values = stat.AxisValueArray.AxisValue
                weight = next(v for v in values if v.AxisIndex == index)
                if fault == 'table':
                    del font['STAT']
                elif fault == 'axis':
                    axes[index].AxisTag = 'wdth'
                elif fault == 'values':
                    stat.AxisValueArray = None
                elif fault == 'weight_class':
                    del font['OS/2'].usWeightClass
                elif fault == 'mismatch':
                    weight.Value = font['OS/2'].usWeightClass = 400
                else:
                    values.append(weight)
                ensure_stat_weight(font, 'SemiBold')
                out = BytesIO()
                font.save(out)
                with TTFont(out) as result:
                    self.assertEqual(result.getTableData('glyf'), outlines)
                    self.assertEqual(result['OS/2'].usWeightClass, 600)
                    fixed = result['STAT'].table
                    tags = [a.AxisTag for a in fixed.DesignAxisRecord.Axis]
                    if fault != 'table':
                        self.assertIn('opsz', tags)
                    self.assertEqual([v.Value for v in fixed.AxisValueArray.AxisValue
                                      if tags[v.AxisIndex] == 'wght'], [600])

    def test_rejects_relabelled_regular(self):
        with TTFont(TARGET / 'GoogleSans-Regular.ttf') as font:
            with self.assertRaises(ValueError):
                ensure_stat_weight(font, 'SemiBold')
