import ctypes as c
import io
import random
import sys
import unittest
from pathlib import Path
from struct import pack

sys.path.insert(0, str(Path(__file__).parent))
from browser_frames import forward_controls, handshake, updates


class FrameTest(unittest.TestCase):
    def test_rejection_closes_before_any_screen_data(self):
        version = b'RFB 003.008\n'
        challenge = b'x' * 16
        rejected = pack('!II', 1, 6) + b'denied'
        server = io.BytesIO(version + b'\x01\x02' + challenge + rejected + b'private')
        client = io.BytesIO(version + b'\x02' + b'y' * 16)
        sent, received = io.BytesIO(), io.BytesIO()
        self.assertFalse(handshake(server, client, sent.write, received.write))
        self.assertEqual(received.getvalue(), version + b'\x01\x02' + challenge + rejected)
        self.assertEqual(server.read(), b'private')

    def test_cursor_and_clipboard_survive_pixel_replacement(self):
        pixel = pack('!HHHHi', 0, 0, 1, 1, 0) + bytes(4)
        cursor = pack('!HHHHi', 0, 0, 1, 1, -239) + b'\xff' * 5
        clipboard = pack('!B3xi', 3, -4) + bytes(4)
        server = io.BytesIO(pack('!HH', 0, 2) + pixel + cursor + clipboard)
        output = io.BytesIO()
        with self.assertRaises(EOFError):
            forward_controls(server, output.write)
        self.assertEqual(output.getvalue(), pack('!HH', 0, 1) + cursor + clipboard)

    def test_scrolling_reconstructs_pixels_without_resending_page(self):
        width, height = 128, 480
        rng = random.Random(7)
        page = [rng.randbytes(width * 4) for _ in range(810)]
        # Fixed toolbar, stationary panel in the middle and a changing footer.
        def view(y):
            return b''.join(page[:40] + page[60+y:210+y] + page[210:250]
                            + page[260+y:489+y] + [page[700+y]])

        stride = width * 4
        for start, end in [(30, 41), (41, 30), (0, 100)]:
            with self.subTest(start=start, end=end):
                prev, current = (c.create_string_buffer(view(i), stride * height) for i in (start, end))
                canvas = bytearray(prev)
                copied = 0
                for top, rows, shift in updates(current, prev, stride, height):
                    dst = slice(top * stride, (top + rows) * stride)
                    if shift:
                        src = (top + shift) * stride
                        canvas[dst] = canvas[src:src + rows * stride]
                        copied += rows
                    else:
                        canvas[dst] = current[dst]
                self.assertTrue(canvas == current.raw)
                self.assertGreater(copied, 360 - 2 * abs(end - start))
        self.assertEqual(list(updates(current, current, stride, height)), [])

    def test_one_changed_pixel_is_preserved(self):
        a = c.create_string_buffer(1024)
        b = c.create_string_buffer(1024)
        b[511] = b"X"
        self.assertEqual(list(updates(b, a, 32, 32)), [(15, 1, 0)])


if __name__ == '__main__':
    unittest.main()
