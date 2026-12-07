# ระบบบันทึกเวลาเข้า-ออกงานด้วยการจดจำใบหน้าแบบ Edge AI บน Raspberry Pi 5 พร้อมแดชบอร์ดกลางสำหรับหลายอุปกรณ์
> **Edge AI Face Recognition Attendance System on Raspberry Pi 5 with Central Management Dashboard**  
> โครงงานสหกิจศึกษา 16 สัปดาห์ สาขาวิชาวิศวกรรมคอมพิวเตอร์

---

## 📌 ภาพรวมโครงการ (Project Overview)

ระบบบันทึกเวลาเข้า-ออกงานของพนักงาน (~200 คน) ด้วยเทคโนโลยีการรู้จำใบหน้าแบบ Edge AI ทำงานประมวลผลบน Raspberry Pi 5 ร่วมกับโมดูลเร่งความเร็ว Hailo-8 (ไม่ส่งสตรีมภาพสดขึ้นคลาวด์ตามหลัก PDPA) มีสถาปัตยกรรมแบบ **Offline-First** เก็บบันทึกข้อมูลลงฐานข้อมูล SQLite ในเครื่องก่อนเสมอ และซิงก์ข้อมูลขึ้นเซิร์ฟเวอร์กลางเมื่อเชื่อมต่อเครือข่าย พร้อมแดชบอร์ดกลางสำหรับติดตามสถานะเครื่อง Kiosk ทุกจุด บริหารจัดการข้อมูลผู้ใช้ และตรวจสอบประวัติการลงเวลาแบบรวมศูนย์

ระบบได้รับการพัฒนาให้มีความสมบูรณ์ระดับองค์กร พร้อมฟังก์ชันสำคัญ:
* **Passive Anti-Spoofing:** รองรับการใช้โมเดล ONNX MiniFASNetV2 และ MiniFASNetV1SE (Threshold เริ่มต้น 0.60) เมื่อมีไฟล์โมเดลที่โค้ดโหลดได้อยู่ใน `kiosk/models/`; หากไม่มีไฟล์ ระบบจะบันทึกคำเตือนและปิดการตรวจจับคนจริง การป้องกันภาพปลอมต้องประเมินด้วยชุดทดสอบจริง
* **Scheduled Meeting Check-In & Device Modes:** ระบบสแกนหน้าลงทะเบียนเข้าประชุมตามวาระที่กำหนดไว้ล่วงหน้า แยกขาดจากตารางลงเวลาทำงานหลักโดยสมบูรณ์ (Complete Isolation) มีระบบคำนวณและเปลี่ยนสถานะการประชุมตามเวลาจริงอัตโนมัติ (`scheduled` ➔ `ongoing` ➔ `completed`) พร้อมรายงานผลแบบ Real-time และส่งออกรายงานการประชุมเป็น **PDF พร้อมรูปถ่ายสแกนใบหน้าจริง**
* **Contract & Inactive Handling:** ตรวจสอบวันสิ้นสุดสัญญาจ้าง (`end_date`) และสถานะพนักงานอัตโนมัติ หากหมดอายุสัญญาจ้าง หน้าจอ Kiosk จะแสดงการ์ดสีแดงแจ้งเตือน `"หมดอายุสัญญาจ้าง"` พร้อมข้อความ `"ไม่บันทึกเวลาเข้า-ออก"` โดยระบบจะส่งภาพถ่ายหลักฐานเข้าแดชบอร์ดเพื่อให้ HR ตรวจสอบ แต่ไม่บันทึกเวลาเข้าและเวลาออก
* **Two-Column Visual Audit Snapshots:** หน้าประวัติการลงเวลาแยกคอลัมน์ **"รูปสแกนเข้า"** และ **"รูปสแกนออก"** เป็น 2 ช่องชัดเจน พร้อมความสามารถคลิกขยายดูภาพสแนปช็อตขนาดใหญ่ (Zoom Modal)
* **Unrecognized Scans Workflow:** ระบบตรวจจับใบหน้าที่ไม่รู้จักหรือสแกนไม่ผ่านเกณฑ์ ส่งภาพสแนปช็อตขึ้นแดชบอร์ดเพื่อให้ผู้ดูแลระบบจับคู่กับพนักงานที่มีอยู่ หรือกดสร้างพนักงานใหม่พร้อมลงทะเบียนใบหน้าจากภาพถ่ายนั้นได้ในคลิกเดียว
* **Warm Minimalist Kiosk UI:** หน้าจอ Kiosk แนวตั้งสไตล์มินิมอลโทนขาวครีม (Warm Off-White / Alabaster) พร้อมฟอนต์ Kanit แสดงรูปโปรไฟล์พนักงาน (Avatar) ทันทีที่บันทึกสำเร็จ และกรอบเล็งใบหน้าแบบ Minimalist Corner Brackets
* **Instant 10s Offline Detection:** ระบบแจ้งเตือนอุปกรณ์หลุดการเชื่อมต่อภายใน 10 วินาที ผ่าน Server-Sent Events (SSE) แบบเรียลไทม์
* **Cross-Platform Fallback:** รองรับการรันและทดสอบได้ทั้งบน **Raspberry Pi 5 (ฮาร์ดแวร์จริงร่วมกับ Hailo-8)** และบน **คอมพิวเตอร์ทั่วไป (PC / Laptop)** ผ่านระบบตรวจจับสภาพแวดล้อมและ CPU Fallback อัตโนมัติ

---

## 🛠️ รายละเอียดฮาร์ดแวร์ (Hardware Specifications)

* **หน่วยประมวลผลหลัก:** Raspberry Pi 5 (8 GB RAM), Raspberry Pi OS Bookworm 64-bit
* **ชิปประมวลผล AI:** Raspberry Pi AI HAT+ 26 TOPS (Hailo-8 M.2, PCIe Gen3)
* **โมดูลกล้อง:** Raspberry Pi Camera Module 3 (Sony IMX708, ออโต้โฟกัส พร้อมระบบกลับด้านภาพแบบกระจกเงา Mirror Mode)
* **จอแสดงผล:** Raspberry Pi Touch Display 7 นิ้ว (ติดตั้งในแนวตั้ง Portrait 480×800)
* **อุปกรณ์เสริม:** Active Cooler, Power Supply 27W USB-C, MicroSD Card 128 GB

---

## 🏛️ สถาปัตยกรรมระบบ (System Architecture)

ระบบประกอบด้วย 3 ส่วนหลัก:

```text
┌──────────────────────────────────────────┐               HTTPS (LAN)              ┌──────────────────────────────────────────┐
│          Kiosk Device (Pi 5)             │ ─────────────────────────────────────> │          Central Server (Docker)         │
│  - AI Pipeline (Hailo-8: SCRFD + ArcFace)│ <───────────────────────────────────── │  - Go REST API (Clean Architecture)      │
│  - Local SQLite (WAL Mode + Retention)   │        Heartbeat, Events & Sync        │  - PostgreSQL Database                   │
│  - Snapshots & Local Avatars Cache       │                                        │  - Realtime SSE Broker (Broadcasting)    │
│  - Minimalist Warm Cream UI (PyQt5)      │                                        │  - Caddy Reverse Proxy (TLS)             │
└──────────────────────────────────────────┘                                        └──────────────────────────────────────────┘
                                                                                                          │
                                                                                                 Web UI   │ (Admin LAN)
                                                                                                          ▼
                                                                                    ┌──────────────────────────────────────────┐
                                                                                    │           Management Dashboard           │
                                                                                    │  - React 18 + Vite + Kanit Typography    │
                                                                                    │  - Devices (10s Instant Offline Detect)  │
                                                                                    │  - Users & Web Face Enrollment           │
                                                                                    │  - Attendance Logs & Visual Snapshots    │
                                                                                    │  - Unrecognized Scans Resolution Modal   │
                                                                                    │  - Granular RBAC Permissions & Audit Log │
                                                                                    └──────────────────────────────────────────┘
```

### 1. Kiosk (Edge Device):
* **AI Pipeline:** SCRFD (Face Detection & 5 Landmarks) ➔ 5-Point Affine Alignment (112×112) ➔ ArcFace MobileFaceNet (512-d Feature Extraction บนชิป Hailo-8) ➔ Vectorized Matrix BLAS Cosine Matching (<1ms)
* **Cross-Platform Fallback:** ตรวจจับชิป Hailo และกล้องอัตโนมัติ หากรันบนคอมพิวเตอร์ทั่วไปจะสลับไปใช้ CPU Fallback และ Webcam/Mock Stream ให้ทดสอบโค้ดได้ทันที
* **Offline-First Storage:** SQLite (WAL mode) เก็บ events, outbox, users, avatars และ embeddings พร้อม retention purge ลบข้อมูลซิงก์แล้วเกิน 7 วันอัตโนมัติ
* **Visual Audit & Unrecognized Captures:** บันทึกภาพสแนปช็อตขณะสแกนสำเร็จและสแกนไม่รู้จัก เข้ารหัส Base64 ส่งเข้า Outbox เพื่อส่งต่อขึ้นเซิร์ฟเวอร์
* **Sync Workers:** แยกเธรดเบื้องหลัง (Batch upload พร้อม Exponential Backoff, ดึงข้อมูลพนักงานด้วย `since=<version>` พร้อมดาวน์โหลดรูป Avatar เก็บลงเครื่อง, Heartbeat รายงานสถานะอุณหภูมิ/FPS/IP)
* **Touchless Kiosk UI:** พัฒนาด้วย PyQt5 ออกแบบขนาดแนวตั้ง (Portrait 480×800) โทนขาวครีมมินิมอล ฟอนต์ Kanit ในตัว ล็อกหน้าจอ Frameless Kiosk ป้องกันการสัมผัส (Touch-proof) พร้อมซ่อนลูกศรเมาส์อัตโนมัติเมื่ออยู่นิ่ง และคีย์ลัดแอดมิน `Ctrl + Q` สำหรับปิดโปรแกรม

### 2. Central Server (เซิร์ฟเวอร์กลาง On-Premise):
* **Backend API:** ภาษา Go (Golang) โครงสร้าง **Clean Architecture** (Gin Framework) ทำงานร่วมกับฐานข้อมูล **PostgreSQL** แบบ Concurrency สูง
* **Device Authentication:** ยืนยันตัวตนเครื่อง Kiosk ด้วย API Key เข้ารหัส Hash ด้วย SHA-256 พร้อม Index Lookup ความเร็วคงที่ $O(1)$
* **Data Integrity & Reconciliation:** จับคู่เวลาเข้า-ออก (First-In, Last-Out Pairing) รองรับช่วงกะ/พักกลางวัน และ Idempotency ผ่าน UUID ของเหตุการณ์
* **Unrecognized Scan Engine:** บริหารจัดการคิวการสแกนที่ไม่รู้จัก รองรับการจับคู่เข้ากับพนักงาน หรือสร้างพนักงานใหม่พร้อมรูปถ่ายโดยอัตโนมัติ
* **Realtime SSE Broker:** สตรีมเหตุการณ์การลงเวลา, สถานะอุปกรณ์ และการจัดการผู้ใช้แบบ Real-Time ส่งตรงถึงหน้าเว็บแดชบอร์ด
* **Single Database Engine:** ใช้ PostgreSQL เป็นฐานข้อมูลหลักเพียงระบบเดียว ป้องกันปัญหา Database Lock และรองรับ Kiosk ขยายตัวได้นับร้อยเครื่อง
* **Deployment:** บรรจุในคอนเทนเนอร์ด้วย Docker Compose พร้อม Caddy ทำหน้าที่ Reverse Proxy และ TLS ภายใน

### 3. Admin Dashboard (แดชบอร์ดกลาง):
* **Frontend:** React 18, Vite, React Router, React Query (@tanstack/react-query), Chart.js, ฟอนต์ Kanit รองรับทั้งการทำงาน Online และ Offline
* **ฟังก์ชันการทำงาน:**
  * **รายการอุปกรณ์ (Devices):** ดูสถานะสดของกล้องทุกตัว ตรวจจับอุปกรณ์หลุดการเชื่อมต่อ (Offline) ภายใน 10 วินาที แสดงค่า FPS, อุณหภูมิ CPU, IP Address, คิว Outbox และออก API Key สำหรับเครื่องใหม่ พร้อมหน้าต่างแก้ไขข้อมูลอุปกรณ์ (Edit Device Modal) ปรับแต่งชื่อ สถานที่ ทิศทาง และสลับโหมดการทำงาน (`attendance` / `meeting`)
  * **ข้อมูลพนักงาน (Users):** จัดการข้อมูลพนักงาน, กำหนดวันเริ่มงานและวันสิ้นสุดสัญญาจ้าง, ตรวจสอบสถานะการทำงาน (ดีไซน์เรียบง่าย ปราศจากไฮไลต์สีพื้นหลังและจุดนำหน้า), พร้อมระบบลงทะเบียนใบหน้าผ่านเว็บ (อัปโหลด 1-5 ภาพส่งไปสร้างเวกเตอร์บนชิป Hailo-8) ในหน้าเดียว
  * **ประวัติการลงเวลา (Attendance):** บันทึกประวัติเวลาเข้า-ออกงาน, แยกคอลัมน์ **"รูปสแกนเข้า"** และ **"รูปสแกนออก"** พร้อมคลิกขยายดูภาพสแนปช็อตขนาดใหญ่, คอลัมน์หมายเหตุแจ้งเตือนหมดอายุสัญญาจ้างหรือตรวจพบ Anti-Spoof, คำนวณชั่วโมงทำงานรวม, กรองตามวันที่/อุปกรณ์, และส่งออกรายงานเป็น Excel (.xls) หรือ CSV (.csv)
  * **การประชุม (Meetings):** จัดการวาระการประชุมตามกำหนดเวลา, ผูกกับเครื่อง Kiosk ประจำห้อง, คำนวณและปรับเปลี่ยนสถานะการประชุมอัตโนมัติตามเวลาจริง (กำหนดการ ➔ กำลังประชุม ➔ เสร็จสิ้น), มอนิเตอร์ผู้เข้าร่วมประชุมแบบสด (ตรงเวลา/มาสาย) และส่งออกรายงานการประชุมเป็น **PDF พร้อมแนบภาพถ่ายสแกนใบหน้าจริง** หรือไฟล์ Excel/CSV
  * **การสแกนที่ไม่รู้จัก (Unrecognized Scans):** ตรวจสอบภาพถ่ายบุคคลที่ไม่ผ่านการจดจำ สามารถกดเลือกจับคู่ลงเวลากับพนักงานที่มีอยู่ หรือกด "สร้างพนักงานใหม่" จากภาพสแกนนั้นได้ทันที
  * **บันทึกประวัติการใช้งาน (Audit Log):** บันทึกประวัติการแก้ไขและกิจกรรมของผู้ดูแลระบบทั้งหมดเพื่อความโปร่งใส
  * **จัดการผู้ดูแลระบบ (Admins Management):** เพิ่ม/แก้ไข/ลบ บัญชีผู้ดูแลระบบ พร้อมระบบ **เปิด-ปิดสิทธิ์การเข้าถึงแต่ละเมนูได้อย่างอิสระ (Granular Menu Permissions)** รายบุคคล
  * **การตั้งค่าระบบและบัญชี (Settings):** เข้าถึงผ่านไอคอนฟันเฟือง ⚙️ รวมศูนย์การเปลี่ยนรหัสผ่านของตนเอง และการตั้งค่าเวลาเข้า-ออกงานมาตรฐาน, ชั่วโมงขั้นต่ำ, และเกณฑ์ความแม่นยำใบหน้า (Cosine Threshold)
* **ความเรียบง่ายและเป็นทางการ:** ส่วนติดต่อผู้ใช้เป็นภาษาไทยล้วน ปราศจากสัญลักษณ์อิโมจิและคำศัพท์ภาษาอังกฤษในวงเล็บ เข้าถึงผ่านเส้นทางตรง `/login`

---

## 📁 โครงสร้างโปรเจกต์ (Project Structure)

```text
.
├── .env.example                # ตัวอย่างคอนฟิกฝั่ง Server และ Docker Compose (PostgreSQL, JWT, Storage)
├── Caddyfile                   # การตั้งค่า Caddy Reverse Proxy + Static Web Serving
├── docker-compose.yml          # คอนฟิกบริการ Server, PostgreSQL และ Caddy
├── document/                   ← โฟลเดอร์เอกสารและรายงานโครงงาน (.docx)
│   ├── project_proposal.docx   # รายงานข้อเสนอโครงงานฉบับสมบูรณ์
│   └── รายงานโครงงาน_ระบบบันทึกเวลาทำงานด้วยการรู้จำใบหน้า_5บท.docx # เล่มรายงานโครงงาน 5 บท
├── docs/                       # เอกสารประกอบโครงงานและคู่มือเพิ่มเติม
│
├── kiosk/                      ← ซอร์สโค้ดฝั่ง Raspberry Pi 5 (Python Flat Layout)
│   ├── config.example.yaml     # คอนฟิกตัวอย่างหลัก (YAML)
│   ├── config.py               # โหลดคอนฟิกจาก YAML / .env พร้อม Fallback
│   ├── main.py                 # จุดเริ่มโปรแกรม Kiosk (เชื่อมต่อ UI + Workers)
│   ├── camera.py               # กล้อง Picamera2 + OpenCV Webcam + Mock Stream พร้อมระบบ Mirror
│   ├── detector.py             # รันโมเดลบนชิป Hailo-8 (SCRFD + ArcFace) พร้อม CPU Fallback
│   ├── alignment.py            # จัดมุมใบหน้า 112×112 จาก 5 Landmarks (Affine Transform)
│   ├── matcher.py              # เทียบเอกลักษณ์ใบหน้าด้วย Cosine Similarity (Vectorized BLAS)
│   ├── database.py             # คลาสจัดการฐานข้อมูล SQLite (WAL Mode, Transactions, Debounce, Outbox)
│   ├── schema.sql              # โครงสร้างตาราง SQLite บน Kiosk (users, outbox, events, embeddings)
│   ├── metrics.py              # ตรวจวัดความร้อน CPU, FPS และจำนวนคิว Outbox
│   ├── requirements.txt        # รายการแพ็กเกจ Python สำหรับ Kiosk
│   ├── models/                 # ไฟล์โมเดลคอมไพล์แล้ว (*.hef) จาก Hailo Model Zoo
│   │   ├── scrfd_2.5g.hef      # ตรวจจับใบหน้าและ 5 Landmarks (ขนาดเล็ก รวดเร็ว)
│   │   ├── scrfd_10g.hef       # ตรวจจับใบหน้าและ 5 Landmarks (ความแม่นยำสูง)
│   │   └── arcface_mobilefacenet.hef # สกัดเวกเตอร์เอกลักษณ์ใบหน้า 512 มิติ
│   ├── scripts/
│   │   ├── download_models.sh  # สคริปต์ดาวน์โหลดโมเดลทางการจาก Hailo Model Zoo S3
│   │   ├── install_service.sh  # สคริปต์ติดตั้ง systemd service สำหรับเปิด Kiosk อัตโนมัติ
│   │   └── setup.sh            # สคริปต์เตรียม Virtualenv และ Dependency
│   ├── tests/                  # ชุดทดสอบ Pytest (Pipeline, Anti-Spoof, Sync, UI)
│   ├── ui/                     # ส่วนติดต่อผู้ใช้ PyQt5 (Portrait 480×800)
│   │   ├── __init__.py
│   │   ├── app.py              # หน้าจอลงเวลาโทนขาวครีมมินิมอล แสดงนาฬิกา กล้อง และการ์ดผลการสแกน
│   │   └── fonts/              # ฟอนต์ Kanit สำหรับแสดงผลภาษาไทยแบบออฟไลน์
│   ├── data/
│   │   └── avatars/            # แคชไฟล์รูปภาพโปรไฟล์พนักงานสำหรับแสดงผลหน้าตู้
│   └── workers/                # เธรดเบื้องหลังแยกการทำงาน
│       ├── recognition_worker.py # ลูปจับภาพ + ประมวลผลใบหน้า + สแนปช็อต + บันทึก Event
│       ├── outbox_worker.py    # ซิงก์ประวัติลงเวลาและภาพสแกนไม่รู้จักขึ้นเซิร์ฟเวอร์
│       ├── user_sync.py        # ซิงก์ข้อมูลพนักงานและรูปโปรไฟล์ลงเครื่องด้วย version-based sync
│       └── heartbeat.py        # ส่งสถานะสุขภาพเครื่อง (CPU Temp, FPS, Outbox, Local IP)
│
└── server/                     ← ฝั่งเซิร์ฟเวอร์องค์กร (Go + PostgreSQL)
    ├── backend/                # ซอร์สโค้ด API เซิร์ฟเวอร์กลาง (Go Clean Architecture)
    │   ├── main.go             # Composition Root (Dependency Injection) & Bootstrapping
    │   ├── internal/
    │   │   ├── config/         # โหลดตัวแปรแวดล้อมและตรวจความพร้อม Production
    │   │   ├── entity/         # Core Entities (admin, attendance, device, enrollment, meeting, settings, user)
    │   │   ├── repository/     # Interface Contracts สำหรับคลังข้อมูล
    │   │   ├── usecase/        # Business Logic (Auth, User, Attendance, Meeting, Sync, Device, Enrollment, Audit, Settings)
    │   │   ├── delivery/
    │   │   │   └── http/       # Gin HTTP Handlers, Router, SSE & Rate-Limit Middleware
    │   │   └── infrastructure/
    │   │       ├── auth/       # Hasher (bcrypt/SHA-256) และ JWT Token Maker
    │   │       ├── database/
    │   │       │   └── postgres/ # PostgreSQL Repositories, Embedded Migrations (migrations/*.sql) & Seed
    │   │       └── util/       # SSE Event Broker และ Token Bucket Rate Limiter
    │   ├── scripts/
    │   │   └── cleanup_snapshots.sh # สคริปต์ล้างไฟล์สแนปช็อตเก่าตามระยะเวลาที่กำหนด
    │   ├── Dockerfile          # Multi-stage Docker build สำหรับ Go Binary
    │   └── go.mod / go.sum     # รายการโมดูล Go
    ├── frontend/               # หน้าเว็บแดชบอร์ดจัดการระบบ (React 18 + Vite)
    │   ├── src/
    │   │   ├── api.js          # HTTP Client พร้อมส่ง JWT Token
    │   │   ├── App.jsx         # จัดการ Layout และระบบนำทาง (Routes)
    │   │   ├── main.jsx        # จุดเริ่มต้นการทำงานของ React
    │   │   ├── components/     # UI Components (Sidebar, StatusBadge, ProtectedRoute)
    │   │   └── pages/          # หน้าเว็บ (Devices, Users, Attendance, Enrollment, Audit, Admins, Login)
    │   ├── public/fonts/       # ฟอนต์ Kanit สำหรับการทำงานแบบออฟไลน์ของเว็บแดชบอร์ด
    │   ├── index.html
    │   ├── vite.config.js
    │   └── package.json
    ├── certs/                  # ใบรับรองความปลอดภัย TLS ภายใน
    └── data/                   # ที่เก็บภาพถ่ายและสแนปช็อตหลักฐาน (enrollment_images, snapshots)
```

---

## 🚀 เริ่มต้นใช้งานและทดสอบ (Getting Started)

ระบบรองรับการรันและทดสอบ 2 รูปแบบ:

### ก. การรันและทดสอบบนคอมพิวเตอร์ทั่วไป (PC / Laptop)

สามารถพัฒนาและทดสอบระบบได้ทันทีก่อนนำไปลง Raspberry Pi 5:

```bash
cd kiosk

# 1. สร้าง Virtual Environment และเปิดใช้งาน
python3 -m venv venv
source venv/bin/activate

# 2. ติดตั้งแพ็กเกจ (สำหรับบนคอมพิวเตอร์สามารถใช้ opencv-python เพื่อแสดงภาพ GUI)
pip install -r requirements.txt
pip install opencv-python

# 3. เตรียมไฟล์คอนฟิก
cp .env.example .env

# 4. รันชุดทดสอบเบื้องต้นของฝั่ง Kiosk (ถ้าติดตั้ง pytest แล้ว)
pytest

# 5. เปิดหน้าจอ Kiosk UI เต็มรูปแบบ (PyQt5 Portrait 480x800)
python main.py
```

> ระบบจะตรวจพบว่าไม่ได้รันบน Pi 5 และจะเปิด **CPU Fallback Mode** พร้อมใช้ Webcam ของคอมพิวเตอร์หรือสร้างภาพจำลองอัตโนมัติ

---

### ข. การรันบน Raspberry Pi 5 + Hailo-8 (ฮาร์ดแวร์จริง)

> **ข้อกำหนดเบื้องต้น:**  
> ติดตั้งแพ็กเกจระบบ Hailo และ Picamera2 บน Raspberry Pi OS Bookworm:
> ```bash
> sudo apt update && sudo apt install -y hailo-all python3-picamera2
> ```

```bash
cd kiosk

# 1. ติดตั้งสภาพแวดล้อม (ดึง System Site Packages เพื่อใช้งาน hailo_platform และ picamera2)
chmod +x scripts/setup.sh
./scripts/setup.sh

# 2. ดาวน์โหลดโมเดลทางการของ Hailo-8 (SCRFD, ArcFace)
chmod +x scripts/download_models.sh
./scripts/download_models.sh

# 3. ตั้งค่าคอนฟิก Kiosk
nano .env

# 4. รันโปรแกรมหลักของ Kiosk เพื่อใช้งานจริงด้วยชิป Hailo-8 และกล้อง Camera Module 3
source venv/bin/activate
python main.py
```

---

### ค. การรันเซิร์ฟเวอร์กลางและแดชบอร์ด (Central Server & Dashboard)

#### วิธีติดตั้งและรันด้วย Docker Compose

ติดตั้ง Docker Engine และ Docker Compose Plugin ก่อน จากนั้นเปิดเทอร์มินัลที่โฟลเดอร์หลักของโปรเจกต์ แล้วเตรียมไฟล์ตั้งค่า:
```bash
cp .env.example .env
openssl rand -hex 32
```

ไฟล์ตัวอย่างตั้ง `ENV=production` และเว้นค่า secret ไว้เพื่อไม่ให้เผลอใช้ค่าตัวอย่างเป็น credential จริง รันคำสั่ง `openssl` สองครั้ง แล้วนำค่าสุ่มที่ได้ไปใส่ใน `.env` โดยใช้ **คนละค่า** สำหรับ `DB_PASSWORD` และ `JWT_SECRET` จากนั้นกำหนด `ADMIN_DEFAULT_PASSWORD` เป็นรหัสผ่านเริ่มต้นที่คาดเดายากก่อนเริ่มระบบ:
```bash
docker compose up -d --build
```

Docker Compose โหลด `.env` จากโฟลเดอร์หลักให้อัตโนมัติ และใช้ค่าร่วมกันระหว่าง PostgreSQL กับ Go Backend ไม่ต้องรัน `set -a` หรือสั่งรัน Backend แยกเอง ระบบจะแจ้งข้อผิดพลาดหากไม่ได้กำหนด `DB_PASSWORD`

เมื่อ Backend เริ่มทำงาน ระบบจะตรวจและใช้ PostgreSQL migrations ที่ยังไม่เคยรัน โดย migration เริ่มต้นสร้างตาราง/คอลัมน์ที่ขาดและบันทึกเวอร์ชันไว้ใน `schema_migrations` ไม่ลบตารางหรือข้อมูลเดิม

ตรวจสอบสถานะและดู log:
```bash
docker compose ps
docker compose logs -f server
```

เมื่อเริ่มระบบแล้ว เปิดแดชบอร์ดที่ `http://localhost` บนเครื่องเซิร์ฟเวอร์ หรือ `http://<IP-ของเครื่องเซิร์ฟเวอร์>` จากเครื่องอื่นในเครือข่าย หากต้องการหยุดบริการ:
```bash
docker compose down
```

---
