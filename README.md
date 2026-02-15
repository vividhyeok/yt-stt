# YT STT (Windows)

유튜브 링크 1개를 넣으면 음성을 텍스트로 전사해서 저장해주는 초소형 앱입니다.
개발자용 문서가 아니라, 바로 써보는 사용자 기준으로 안내합니다.

## 화면 미리보기

### 메인 화면

![메인 화면](image1.png)

### 설정 화면

![설정 화면](image2.png)

## 이 앱으로 할 수 있는 것

- 유튜브 링크 1개 전사
- `TXT` 또는 `MD(옵시디언용)` 저장
- 전사 전 예상 비용(원화) 확인
- 문장 N개마다 타임라인 표시

## 시작 전 준비

1. OpenAI API 키
- 설정 화면에서 입력합니다.

2. ffmpeg 설치
- 예시(Windows, winget):
```powershell
winget install Gyan.FFmpeg
```

3. yt-dlp 설치
- 예시(Windows, winget):
```powershell
winget install yt-dlp.yt-dlp
```

설치 후 확인:
```powershell
ffmpeg -version
yt-dlp --version
```

## 사용 방법

1. `ytstt.exe` 실행
2. 메인에서 `설정` 클릭
3. 아래 항목 저장
- `OPENAI_API_KEY`
- 저장 폴더
- 출력 포맷 (`TXT` / `MD`)
- N문장마다 타임라인 값 (1 이상)
- 과금 확인 ON/OFF, 임계값, 환율
4. 메인 화면에 유튜브 링크 입력 (또는 `붙여넣기` 버튼)
5. `시작` 클릭
6. 비용 확인 팝업이 뜨면 진행/취소 선택

## 저장 결과

- TXT: `{저장폴더}/{채널}/{제목 (video_id)}.txt`
- MD: `{저장폴더}/{채널}/{제목 (video_id)}.md`

두 포맷 모두 단일 파일만 생성됩니다.

## MD(옵시디언) 형식

MD 저장 시 옵시디언에서 바로 읽기 좋은 형태로 생성됩니다.

- YAML frontmatter 포함
- `generated_at`, `generated_date` 포함
- 본문 상단 메타 정보 + 타임라인 블록

## 자주 발생하는 문제

- `오류: API 키 없음`
- 설정에서 키를 저장하세요.

- `오류: ffmpeg 없음`
- ffmpeg 설치 후 PATH를 확인하세요.

- `오류: yt-dlp 없음`
- yt-dlp 설치 후 PATH를 확인하세요.

- `공개 영상이어도 봇 확인 차단`
- 앱이 자동 재시도를 수행합니다(`cookies-from-browser`, impersonate 등).
- 그래도 실패하면:
  - yt-dlp를 최신으로 업데이트
  - `ytstt.exe`와 같은 폴더에 최신 `yt-dlp.exe` 배치
  - 필요 시 `cookies.txt` 사용

## 선택 환경변수(필요할 때만)

- `YTSTT_YTDLP_PATH`: 사용할 `yt-dlp.exe` 직접 지정
- `YTSTT_COOKIES_FILE`: `cookies.txt` 경로 지정

예시:
```powershell
$env:YTSTT_YTDLP_PATH="C:\tools\yt-dlp.exe"
$env:YTSTT_COOKIES_FILE="C:\tools\cookies.txt"
.\ytstt.exe
```

## 참고

- STT 모델: `gpt-4o-mini-transcribe`
- 예상 비용은 환율/올림 규칙 기반 추정치입니다.
