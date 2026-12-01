import os
import unittest
from unittest import mock

import locations


class TestLocations(unittest.TestCase):
    def test_areas_come_from_core_api(self):
        pages = {
            1: {'areas': [{'id': 'r1', 'name': 'Greater Accra Region'}, {'id': 'r2', 'name': 'Volta Region'}]},
            2: {'areas': [{'id': 'd1', 'name': 'Ho Municipal'}, {'id': 'd2', 'name': 'Tema'}]},
        }
        fetch = lambda url: pages[int(url[-1])]
        with mock.patch.dict(os.environ, {'NSP_COUNTRY': 'GH', 'NSP_CORE_API_URL': 'http://core-api:8080/'}):
            names = locations.load_locations(fetch)
            self.assertIn('ho municipal', names)
            self.assertNotIn('lagos', names)
            # Longer names first, so "Greater Accra Region" wins over a shorter overlap.
            self.assertEqual(names[0], 'greater accra region')
            found = locations.locations_regex(names).findall('armed men seen in tema and ho municipal')
            self.assertEqual(sorted(found), ['ho municipal', 'tema'])
            self.assertIsNone(locations.plate_pattern())

    def test_fallbacks(self):
        with mock.patch.dict(os.environ, {'NSP_COUNTRY': 'NG', 'NSP_CORE_API_URL': ''}):
            self.assertIn('lagos', locations.load_locations())
            self.assertIsNotNone(locations.plate_pattern())
        with mock.patch.dict(os.environ, {'NSP_COUNTRY': 'KE', 'NSP_CORE_API_URL': 'http://down'}):
            def down(url):
                raise OSError('unreachable')
            self.assertEqual(locations.load_locations(down), [])
            self.assertIsNone(locations.locations_regex([]))
        with mock.patch.dict(os.environ, {'NSP_COUNTRY': 'KE', 'NSP_PLATE_PATTERN': r'\b(K[A-Z]{2} ?\d{3}[A-Z]?)\b'}):
            self.assertTrue(locations.plate_pattern())
        with mock.patch.dict(os.environ, {'NSP_COUNTRY': 'NGA'}):
            self.assertEqual(locations.country(), 'NG')


if __name__ == '__main__':
    unittest.main()
