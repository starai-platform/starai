import type { SupportedUILocale } from "@/i18n/dictionaries";

// Authored field names, options and campaign copy retain the publisher's text.
const index: Record<SupportedUILocale, number> = {
  "zh-CN": 0, "en-US": 1, "ja-JP": 2, "ko-KR": 3, "vi-VN": 4,
};

const messages = {
  back: ["返回表单", "Back to form", "フォームに戻る", "양식으로 돌아가기", "Quay lại biểu mẫu"],
  home: ["返回工作台", "Back to workspace", "ワークスペースに戻る", "작업실로 돌아가기", "Về không gian làm việc"],
  submit: ["确认提交", "Submit", "送信", "제출", "Gửi"],
  login: ["登录后填写", "Sign in to continue", "ログインして入力", "로그인 후 작성", "Đăng nhập để tiếp tục"],
  success: ["提交成功", "Submitted", "送信完了", "제출 완료", "Đã gửi"],
  receipt: ["回执编号", "Reference no.", "受付番号", "접수 번호", "Mã xác nhận"],
  submitted: ["提交时间", "Submitted at", "送信日時", "제출 일시", "Thời gian gửi"],
  details: ["查看详情", "View details", "詳細を見る", "자세히 보기", "Xem chi tiết"],
  remaining: ["剩余名额", "Places left", "残り枠", "남은 인원", "Chỗ còn lại"],
  starts: ["开始收集", "Opens", "受付開始", "접수 시작", "Mở lúc"],
  ends: ["截止时间", "Closes", "締切", "접수 마감", "Đóng lúc"],
  upcoming: ["尚未开始", "Not open yet", "受付開始前", "아직 시작되지 않았습니다", "Chưa mở"],
  full: ["名额已满", "All places filled", "満員です", "정원 마감", "Đã đủ chỗ"],
  ended: ["收集已截止", "Submissions closed", "受付終了", "접수가 마감되었습니다", "Đã đóng đăng ký"],
  paused: ["暂时停止收集", "Submissions paused", "受付一時停止中", "접수가 일시 중지되었습니다", "Tạm dừng nhận phản hồi"],
  archived: ["活动已结束", "Event ended", "イベント終了", "이벤트 종료", "Sự kiện đã kết thúc"],
  unavailable: ["表单不可用", "Form unavailable", "フォームが利用できません", "양식을 사용할 수 없습니다", "Biểu mẫu không khả dụng"],
  required: ["请完成此项", "Required", "必須項目です", "필수 항목입니다", "Mục bắt buộc"],
  select: ["请选择", "Choose an option", "選択してください", "선택하세요", "Hãy chọn"],
  invalid: ["请检查填写内容", "Check your answer", "入力内容をご確認ください", "입력 내용을 확인하세요", "Kiểm tra câu trả lời"],
  phone: ["请填写有效手机号", "Enter a valid phone number", "有効な電話番号を入力してください", "올바른 전화번호를 입력하세요", "Nhập số điện thoại hợp lệ"],
  email: ["请填写有效邮箱", "Enter a valid email", "有効なメールアドレスを入力してください", "올바른 이메일을 입력하세요", "Nhập email hợp lệ"],
  integer: ["请填写整数", "Enter a whole number", "整数を入力してください", "정수를 입력하세요", "Nhập số nguyên"],
  length: ["字符数", "Characters", "文字数", "글자 수", "Số ký tự"],
  choices: ["选择项数", "Choices", "選択数", "선택 수", "Số lựa chọn"],
  range: ["允许范围", "Allowed range", "入力範囲", "허용 범위", "Phạm vi"],
  duplicate: ["请勿重复提交", "Already submitted", "送信済みです", "이미 제출했습니다", "Đã gửi trước đó"],
  changed: ["表单已更新，请核对内容后重新提交。", "This form has changed. Check your answers and submit again.", "フォームが更新されました。内容を確認して再送信してください。", "양식이 변경되었습니다. 내용을 확인하고 다시 제출하세요.", "Biểu mẫu đã thay đổi. Kiểm tra câu trả lời rồi gửi lại."],
  captcha: ["验证码错误或已过期，请重新填写。", "Invalid or expired code. Try again.", "確認コードが無効です。再入力してください。", "인증 코드가 올바르지 않거나 만료되었습니다.", "Mã không hợp lệ hoặc đã hết hạn."],
  retry: ["请求失败，请稍后重试。", "Request failed. Please try again.", "通信に失敗しました。もう一度お試しください。", "요청에 실패했습니다. 다시 시도하세요.", "Yêu cầu thất bại. Vui lòng thử lại."],
  rate: ["操作频繁，请稍后重试。", "Too many attempts. Please wait.", "しばらくしてからお試しください。", "잠시 후 다시 시도하세요.", "Quá nhiều yêu cầu. Vui lòng thử lại sau."],
  image: ["活动图片", "Event image", "イベント画像", "이벤트 이미지", "Ảnh sự kiện"],
} satisfies Record<string, [string, string, string, string, string]>;

export type FormLabels = Record<keyof typeof messages, string>;

export function formLabels(locale: string): FormLabels {
  const i = index[locale as SupportedUILocale] ?? 1;
  return Object.fromEntries(Object.entries(messages).map(([key, values]) => [key, values[i]])) as FormLabels;
}
