# Local Mobile Testing

This flow runs the Go API on your computer and the Flutter app on your physical phone.

## 1. Find Your Computer IP

In PowerShell:

```powershell
Get-NetIPAddress -AddressFamily IPv4 |
  Where-Object { $_.InterfaceAlias -notmatch 'Loopback' -and $_.IPAddress -notlike '169.254*' } |
  Select-Object InterfaceAlias,IPAddress
```

Use the Wi-Fi or Ethernet IP reachable from your phone, for example `192.168.1.42`.

## 2. Start The Backend

From the project root:

```powershell
cd C:\Users\mrcai\bedrock\oo\bedrock-aws\m_saude

$env:M_SAUDE_ALLOW_INSECURE_DEV_KEY="true"
$env:M_SAUDE_ADDR="0.0.0.0:8080"
$env:M_SAUDE_PUBLIC_BASE_URL="http://YOUR_COMPUTER_IP:8080"

go run ./cmd/api
```

Keep this terminal open. For local-only testing, the default patient token is:

```text
patient-dev-token
```

If your phone cannot reach the API, allow inbound TCP 8080 in Windows Firewall from an Administrator PowerShell:

```powershell
New-NetFirewallRule -DisplayName "M Saude API 8080" -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8080
```

## 3. Run The Flutter App On Your Phone

Plug in your Android phone, enable Developer options and USB debugging, then:

```powershell
cd C:\Users\mrcai\bedrock\oo\bedrock-aws\m_saude\mobile
flutter pub get
flutter devices
flutter run --dart-define API_BASE_URL=http://YOUR_COMPUTER_IP:8080
```

For the Android emulator, use this instead:

```powershell
flutter run --dart-define API_BASE_URL=http://10.0.2.2:8080
```

For iPhone, build from macOS with Xcode installed. Use the same LAN IP URL and accept the local-network permission prompt.

## 4. First Test

1. Open the app.
2. Confirm the API URL is `http://YOUR_COMPUTER_IP:8080`.
3. Confirm the token is `patient-dev-token`.
4. Tap the connection test button.
5. Pick an image from the gallery or camera.
6. Add an exam type and date.
7. Tap `Run OCR and save`.
8. Load saved exams and create a share link.

## Notes

- The local setup uses HTTP and an insecure development encryption key. Use HTTPS and real key management before handling real patient data.
- If Tesseract is not installed on your computer, the backend still stores the image, but OCR will be marked as skipped or failed.
- A share with no `Doctor or hospital ID` is link-only. If you set a grantee ID such as `doctor-demo`, the doctor/hospital bearer token is also required.
