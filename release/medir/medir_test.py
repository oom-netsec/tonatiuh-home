import unittest
from medir import fallos_de_mas, percentil, sectores


class T(unittest.TestCase):
    def test_percentil(self):
        self.assertEqual(percentil(range(1, 101), 95), 95)
        self.assertEqual(percentil([7], 95), 7)
        self.assertEqual(percentil([3, 1, 2], 50), 2)
        self.assertEqual(percentil(range(1, 21), 95), 19)
        with self.assertRaises(ValueError):
            percentil([], 95)

    def test_fallos(self):
        self.assertFalse(fallos_de_mas(0, 1)); self.assertFalse(fallos_de_mas(6, 120)); self.assertTrue(fallos_de_mas(7, 120)); self.assertTrue(fallos_de_mas(1, 1))

    def test_sectores(self):
        t = " 179 0 mmcblk0 1 2 3 4 5 6 777 8 9 10 11\n 179 1 mmcblk0p1 1 2 3 4 5 6 55 8 9 10 11\n"
        self.assertEqual(sectores(t, "mmcblk0"), 777)
        self.assertIsNone(sectores(t, "sda"))


unittest.main()
