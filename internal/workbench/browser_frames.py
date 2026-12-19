"""Local viewer for a 24-bit Xvnc desktop. Only the pixel source changes.

The viewer still authenticates with Xvnc and uses its cursor, clipboard and
input handling. A frame request is a credit, never a queue of old snapshots.
"""
import ctypes as c
import io
import os
import select
import socket
import sys
import threading
import zlib
from collections import Counter
from struct import pack, unpack

libc = c.CDLL('msvcrt' if os.name == 'nt' else None, use_errno=True)
memcmp = libc.memcmp
memcmp.argtypes = (c.c_void_p, c.c_void_p, c.c_size_t)


def updates(current, previous, stride, height):
    """Yield destination rows and an optional signed CopyRect source offset."""
    if previous is None:
        yield 0, height, 0
        return
    # Sample row fingerprints to find the most likely displacement. Hashes
    # only propose a shift. Every reused pixel must pass a byte comparison.
    new, old = memoryview(current).cast('B'), memoryview(previous).cast('B')
    step = max(1, height // 64)
    anchors = {}
    for y in range(0, height, step):
        i = y * stride
        key = zlib.crc32(new[i:i+stride])
        if key != zlib.crc32(old[i:i+stride]):
            anchors[key] = y if key not in anchors else None
    votes = Counter()
    if anchors:
        for y in range(height):
            i = y * stride
            target = anchors.get(zlib.crc32(old[i:i+stride]))
            if target is not None and abs(y - target) <= height // 2:
                votes[y - target] += 1
    shift = max(votes, key=votes.get, default=0)

    a, b = c.addressof(current), c.addressof(previous)
    moves, changes = [], []
    y = 0
    while y < height:
        i = y * stride
        # Most scrolls consist of a few long runs. Compare these in blocks.
        n = min(32, height - y)
        while True:
            if (shift and 0 <= y + shift <= height - n and
                    not memcmp(a + i, b + i + shift * stride, n * stride)):
                runs = moves
            elif not memcmp(a + i, b + i, n * stride):
                runs = None
            elif n > 1:
                n = 1
                continue
            else:
                runs = changes
            break
        if runs is not None:
            if runs and runs[-1][0] + runs[-1][1] == y:
                runs[-1][1] += n
            else:
                runs.append([y, n])
        y += n

    # Copy in memmove order, before painting any newly exposed rows.
    for y, n in (moves if shift > 0 else reversed(moves)):
        yield y, n, shift
    for y, n in changes:
        yield y, n, 0


def tight_length(size):
    result = bytearray()
    for _ in range(2):
        if size < 128:
            break
        result.append((size & 127) | 128)
        size >>= 7
    result.append(size)
    return result


def rectangles(current, previous, width, height, compressor):
    from PIL import Image
    stride = width * 4
    pixels = memoryview(current).cast('B')
    for y, rows, shift in updates(current, previous, stride, height):
        if shift:
            yield pack('!HHHHiHH', 0, y, width, rows, 1, 0, y + shift)
            continue
        # Bound the Tight length even for an incompressible image. Small
        # strips are lossless, so newly revealed text stays sharp.
        large = rows > height // 3
        block = min(512, 512000 // width)
        for top in range(y, y + rows, block):
            n = min(block, y + rows - top)
            raw = pixels[top*stride:(top+n)*stride]
            image = Image.frombytes('RGB', (width, n), raw, 'raw', 'BGRX')
            if large:
                buf = io.BytesIO()
                image.save(buf, 'JPEG', quality=92, subsampling=0)
                data = buf.getvalue()
                yield pack('!HHHHiB', 0, top, width, n, 7, 0x90) + tight_length(len(data)) + data
            else:
                data = compressor.compress(image.convert('RGBA').tobytes()) + compressor.flush(zlib.Z_SYNC_FLUSH)
                yield pack('!HHHHiI', 0, top, width, n, 6, len(data)) + data


class Screen:
    """Two private MIT-SHM buffers and damage-driven capture on one X connection."""

    def __init__(self):
        from Xlib import display, X
        from Xlib.ext import damage
        from Xlib.protocol import rq

        # python-xlib has DAMAGE but no MIT-SHM bindings.
        class Attach(rq.Request):
            _request = rq.Struct(rq.Card8('opcode'), rq.Opcode(1), rq.RequestLength(),
                                 rq.Card32('segment'), rq.Card32('shmid'), rq.Pad(4))

        class Detach(rq.Request):
            _request = rq.Struct(rq.Card8('opcode'), rq.Opcode(2), rq.RequestLength(),
                                 rq.Card32('segment'))

        class GetImage(rq.ReplyRequest):
            _request = rq.Struct(rq.Card8('opcode'), rq.Opcode(4), rq.RequestLength(),
                                 rq.Drawable('root'), rq.Pad(4), rq.Card16('width'),
                                 rq.Card16('height'), rq.Card32('planes'), rq.Opcode(X.ZPixmap),
                                 rq.Pad(3), rq.Card32('segment'), rq.Card32('offset'))
            _reply = rq.Struct(rq.ReplyCode(), rq.Card8('depth'), rq.Card16('sequence_number'),
                               rq.ReplyLength(), rq.Pad(4), rq.Card32('size'), rq.Pad(16))

        self.display = display.Display()
        self.root = self.display.screen().root
        self.display.damage_query_version()
        self.damage = self.root.damage_create(damage.DamageReportNonEmpty)
        self.root.change_attributes(event_mask=X.StructureNotifyMask)
        self.extension = dict(display=self.display.display,
                              opcode=self.display.query_extension('MIT-SHM').major_opcode)
        self.attach, self.detach, self.read = Attach, Detach, GetImage
        self.segment = None
        self.size = None
        self.previous = None
        libc.shmat.restype = c.c_void_p
        libc.shmdt.argtypes = (c.c_void_p,)

    def resize(self, width, height):
        if self.segment is not None:
            self.detach(**self.extension, segment=self.segment)
            self.display.display.free_resource_id(self.segment)
            libc.shmdt(self.address)
        size = width * height * 4
        if not 0 < size <= 128 << 20:
            raise ValueError('Unsupported display size')
        shmid = libc.shmget(0, size * 2, 0o600)
        if shmid < 0:
            raise OSError(c.get_errno())
        try:
            self.address = libc.shmat(shmid, None, 0)
        finally:
            # Linux permits attach after IPC_RMID. Even a killed viewer leaves
            # no segment once its X connection and process have gone away.
            libc.shmctl(shmid, 0, None)
        if self.address == c.c_void_p(-1).value:
            raise OSError(c.get_errno())
        self.segment = self.display.display.allocate_resource_id()
        self.attach(**self.extension, segment=self.segment, shmid=shmid)
        self.size = width, height
        self.previous = None
        self.buffers = [(c.c_ubyte * size).from_address(self.address + i * size) for i in range(2)]

    def capture(self):
        from Xlib.error import BadMatch
        while self.display.pending_events():
            self.display.next_event()
        self.display.damage_subtract(self.damage)
        geometry = self.root.get_geometry()
        size = geometry.width, geometry.height
        if self.size != size:
            self.resize(*size)
        current = self.buffers[0] if self.previous is self.buffers[1] else self.buffers[1]
        try:
            reply = self.read(**self.extension, root=self.root, width=size[0], height=size[1],
                              planes=0xffffffff, segment=self.segment,
                              offset=c.addressof(current) - self.address)
        except BadMatch:
            # The root shrank between GetGeometry and GetImage.
            self.size = None
            return None
        if reply.depth != 24 or reply.size != len(current):
            raise ValueError('Unsupported framebuffer format')
        return current


def read(stream, length):
    if length > 4 << 20:
        raise ValueError('Oversized message')
    data = stream.read(length)
    if len(data) != length:
        raise EOFError
    return data


def handshake(server, client, send, write):
    # Pass through the existing Xvnc RFB 3.8 VncAuth exchange. Never open
    # the X display until this exact server has accepted the viewer.
    version = b'RFB 003.008\n'
    if read(server, 12) != version:
        return False
    write(version)
    if read(client, 12) != version:
        return False
    send(version)
    if read(server, 2) != b'\x01\x02':
        return False
    write(b'\x01\x02')
    if read(client, 1) != b'\x02':
        return False
    send(b'\x02')
    write(read(server, 16))
    send(read(client, 16))
    status = read(server, 4)
    write(status)
    if status != bytes(4):
        length = read(server, 4)
        write(length + read(server, int.from_bytes(length)))
        return False
    send(read(client, 1))
    header = read(server, 24)
    write(header + read(server, int.from_bytes(header[-4:])))
    return True


def forward_inputs(client, send, wake):
    # Only the messages negotiated by the local noVNC viewer. Keep a tiny
    # incremental request outstanding for Xvnc's cursor and LED events.
    while True:
        kind = read(client, 1)[0]
        if kind == 3:
            request = read(client, 9)
            send(pack('!BBHHHH', 3, 1, 0, 0, 1, 1))
            wake.sendall(request[:1])
            continue
        if kind == 2:
            count = int.from_bytes(read(client, 3)[1:])
            encodings = unpack('!' + str(count) + 'i', read(client, count * 4))
            # The relay sends CopyRect, Tight and Zlib. Keep Xvnc itself
            # on Raw so its pixel stream cannot affect our decoders.
            allowed = (-239, -258, -261, -307, -308, -223, -316, -1063131698, -312)
            codes = [0] + [e for e in encodings if e in allowed]
            data = pack('!BH' + str(len(codes)) + 'i', 0, len(codes), *codes)
        elif kind == 6:
            data = read(client, 7)
            data += read(client, abs(int.from_bytes(data[3:], signed=True)))
        elif kind == 248:
            data = read(client, 8)
            data += read(client, data[-1])
        elif kind == 5:
            data = read(client, 5)
            if data[0] & 128:
                data += read(client, 1)
        elif kind == 0:
            data = read(client, 19)
            if data[3:16] != bytes.fromhex('2018000100ff00ff00ff000810'):
                raise ValueError('Unsupported pixel format')
        elif kind in (4, 255):
            data = read(client, 7 if kind == 4 else 11)
        else:
            raise ValueError('Unexpected client message')
        send(bytes([kind]) + data)


def forward_controls(server, write):
    while True:
        kind = read(server, 1)[0]
        if kind == 0:
            count = int.from_bytes(read(server, 3)[1:])
            rects = []
            for _ in range(count):
                header = read(server, 12)
                _, _, w, h, code = unpack('!HHHHi', header)
                if code == 0:
                    read(server, w * h * 4)
                    continue
                if code == -308:
                    screens = read(server, 4)
                    read(server, screens[0] * 16)
                    continue  # geometry accompanies the matching capture
                if code == -223:
                    continue
                if code == -239:
                    body = read(server, (w * 4 + (w + 7) // 8) * h)
                elif code == -307:
                    length = read(server, 4)
                    body = length + read(server, int.from_bytes(length))
                elif code in (-258, -261, -316):
                    body = read(server, int(code == -261))
                else:
                    raise ValueError('Unexpected Xvnc encoding')
                rects.append(header + body)
            if rects:
                write(pack('!HH', 0, len(rects)) + b''.join(rects))
        elif kind in (3, 248):
            header = read(server, 7 if kind == 3 else 8)
            length = abs(int.from_bytes(header[3:], signed=True)) if kind == 3 else header[-1]
            write(bytes([kind]) + header + read(server, length))
        elif kind == 2:
            write(b'\x02')
        else:
            raise ValueError('Unexpected Xvnc message')


def frames(screen, requests, write):
    compressor = zlib.compressobj(1)
    size = None
    pending = False
    while True:
        watch = [requests]
        if pending:
            watch.append(screen.display)
        ready, _, _ = select.select(watch, [], [], 0 if pending and screen.display.pending_events() else None)
        if requests in ready:
            batch = requests.recv(4096)
            if not batch:
                return
            pending = True
            if 0 in batch:
                screen.previous = None
        if screen.previous is not None and not screen.display.pending_events():
            continue
        current = screen.capture()
        if current is None:
            continue
        rects = list(rectangles(current, screen.previous, *screen.size, compressor))
        if not rects:
            continue
        if size != screen.size:
            size = screen.size
            rects.insert(0, pack('!HHHHi', 0, 0, *size, -223))
        write(pack('!HH', 0, len(rects)) + b''.join(rects))
        screen.previous = current
        pending = False


def run():
    os.environ['DISPLAY'] = ':' + open('display').read().strip()
    os.environ['XAUTHORITY'] = os.path.abspath('Xauthority')
    sock = socket.socket(socket.AF_UNIX)
    sock.connect('vnc.sock')
    server = sock.makefile('rb')
    client = os.fdopen(os.dup(0), 'rb')
    output = threading.Lock()

    def write(data):
        with output:
            remaining = memoryview(data)
            while remaining:
                remaining = remaining[os.write(1, remaining):]

    if not handshake(server, client, sock.sendall, write):
        return
    screen = Screen()
    requests, wake = socket.socketpair()

    def relay(fn, *args):
        try:
            fn(*args)
        except (EOFError, OSError):
            pass
        finally:
            wake.shutdown(socket.SHUT_WR)
            sock.shutdown(socket.SHUT_RDWR)

    # Input must not wait behind a full-page JPEG encode or a blocked writer.
    threading.Thread(target=relay, args=(forward_inputs, client, sock.sendall, wake), daemon=True).start()
    threading.Thread(target=relay, args=(forward_controls, server, write), daemon=True).start()
    frames(screen, requests, write)


if __name__ == '__main__':
    try:
        run()
    except (EOFError, BrokenPipeError):
        pass
