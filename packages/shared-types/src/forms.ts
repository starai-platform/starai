export type FormBlockType =
  | "text"
  | "textarea"
  | "number"
  | "phone"
  | "email"
  | "wechat"
  | "radio"
  | "checkbox"
  | "select"
  | "date"
  | "region"
  | "consent"
  | "description"
  | "heading"
  | "carousel";
export type FormAnswer = string | number | boolean | string[];
export interface FormBlock {
  id: string;
  type: FormBlockType;
  label?: string;
  placeholder?: string;
  help?: string;
  required?: boolean;
  min?: number | string;
  max?: number | string;
  min_length?: number;
  max_length?: number;
  integer?: boolean;
  options?: { id: string; label: string }[];
  default_value?: string | string[];
  url?: string;
  slides?: { url: string; alt?: string; link?: string }[];
  ratio?: "16:9" | "2:1";
  fit?: "cover" | "contain";
  interval_ms?: number;
}

export interface FormRules {
  access: "login" | "public";
  unique_by: string[];
  capacity: number;
  starts_at?: string;
  ends_at?: string;
  show_remaining?: boolean;
  captcha?: boolean;
  retention_days?: number;
}

export interface FormDesign {
  schema_version: 1;
  title: string;
  description?: string;
  event_info?: string;
  accent_color?: string;
  blocks: FormBlock[];
  rules: FormRules;
  submit_label?: string;
  success_message?: string;
  success_label?: string;
  success_url?: string;
}

export type FormAvailability = "draft" | "open" | "upcoming" | "full" | "ended" | "paused" | "archived";
export interface UniversalForm {
  id: number;
  code: string;
  title: string;
  status: "draft" | "published" | "paused" | "archived";
  availability: FormAvailability;
  revision: number;
  version: number;
  submission_count: number;
  capacity: number;
  starts_at?: string;
  ends_at?: string;
  updated_at: string;
  created_at: string;
  draft?: FormDesign;
  published?: FormDesign;
  banner_count?: number;
}

export interface FormReceipt {
  receipt_no: string;
  created_at: string;
}
export interface PublicForm {
  code: string;
  availability: FormAvailability;
  version: number;
  design: FormDesign;
  logged_in: boolean;
  receipt?: FormReceipt;
  remaining?: number;
}
