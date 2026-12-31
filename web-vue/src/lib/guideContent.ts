// Hướng dẫn bám theo các màn hình và giới hạn đang có; không mô tả tính năng dự kiến như đã triển khai.
import type { Feature } from '../types/auth'

export type GuideLink = { path: string; label: string; feature?: Feature; owner?: boolean; admin?: boolean }
export type GuideBlock = { title: string; steps: string[]; note?: string }
export type GuideTopic = { id: string; title: string; summary: string; blocks: GuideBlock[]; links: GuideLink[] }

export const guideTopics: GuideTopic[] = [
  {
    "id": "start",
    "title": "Bắt đầu với PagePilot",
    "summary": "Thiết lập theo thứ tự để kết nối kênh bán hàng, tạo nội dung, chăm sóc khách và theo dõi đơn hàng.",
    "blocks": [
      {
        "title": "Quy trình thiết lập lần đầu",
        "steps": [
          "Đăng nhập bằng tài khoản được cấp. Mở Tổng quan để xem tình trạng Fanpage, tin chưa đọc và các chức năng bạn có quyền sử dụng.",
          "Kết nối Fanpage Facebook của bạn; kiểm tra trạng thái kết nối và thử nhận tin khách.",
          "Tạo website bán hàng, thêm sản phẩm có tên, mô tả, ảnh, giá, tồn kho chính xác rồi xuất bản website.",
          "Thử đăng một bài và trả lời một hội thoại bằng các công cụ sẵn có. Sau đó bật AI Agent ở chế độ bản nháp để kiểm tra nội dung trước khi cấp quyền đăng hoặc gửi thật.",
          "Mở Đơn hàng và Thống kê của website để theo dõi đơn, thanh toán và hiệu quả; phân công nhân viên khi cần."
        ]
      },
      {
        "title": "Vận hành hằng ngày",
        "steps": [
          "Kiểm tra tin mới, tồn kho và đơn hàng trước khi lên lịch nội dung. Xem các bản nháp AI, chọn nội dung phù hợp và kiểm tra kết quả sau khi đăng.",
          "Tắt hoặc tạm dừng từng tác vụ khi cần. Tắt AI Agent không đồng nghĩa với tắt các tính năng đăng bài, AI Auto hoặc chăm sóc khách cũ."
        ]
      }
    ],
    "links": [
      {
        "path": "/",
        "label": "Mở Tổng quan"
      },
      {
        "path": "/pages",
        "label": "Mở Fanpage",
        "feature": "pages"
      },
      {
        "path": "/sites",
        "label": "Mở Website bán hàng",
        "feature": "sites"
      }
    ]
  },
  {
    "id": "pages",
    "title": "Kết nối Fanpage",
    "summary": "Đưa các Fanpage thuộc quyền quản lý của bạn về cùng một nơi.",
    "blocks": [
      {
        "title": "Đồng bộ và kết nối",
        "steps": [
          "Vào Fanpage, chọn Đồng bộ từ FB để lấy danh sách Page từ tài khoản Facebook có quyền quản lý. Chọn các Page cần gộp và xác nhận.",
          "Nếu đồng bộ không phù hợp, dùng Gộp Page mới với Page ID, tên và Page Access Token hợp lệ. Chỉ kết nối các Page bạn có quyền quản lý.",
          "Kiểm tra trạng thái kết nối, thử đồng bộ tin nhắn. Khi token hết hạn hoặc bị thu hồi, kết nối lại bằng tài khoản có đủ quyền."
        ],
        "note": "Không chia sẻ Access Token hoặc mã bí mật qua tin nhắn. Các quyền Meta và giới hạn tài khoản có thể ảnh hưởng đến thao tác kết nối, đăng bài và gửi tin."
      }
    ],
    "links": [
      {
        "path": "/pages",
        "label": "Mở Fanpage",
        "feature": "pages"
      }
    ]
  },
  {
    "id": "shop",
    "title": "Website, sản phẩm và đơn hàng",
    "summary": "Tạo cửa hàng có dữ liệu chính xác để khách mua hàng và AI có nguồn thông tin đáng tin cậy.",
    "blocks": [
      {
        "title": "Tạo và xuất bản cửa hàng",
        "steps": [
          "Vào Website bán hàng, bấm Tạo website, đặt tên và đường dẫn. Mở Chỉnh sửa để thiết kế bố cục, thông tin thương hiệu, liên hệ và chính sách.",
          "Mở Sản phẩm của website, chọn Thêm sản phẩm. Nhập tên, mô tả, ảnh hoặc video, giá, tồn kho, SKU và phân loại nếu có. Bật trạng thái bán rồi lưu.",
          "Xuất bản website từ trình chỉnh sửa; mở đường dẫn công khai và thử xem sản phẩm, giỏ hàng, đặt hàng trước khi quảng bá."
        ]
      },
      {
        "title": "Theo dõi đơn và hiệu quả",
        "steps": [
          "Từ danh sách website, bấm Đơn hàng để xem đơn, cập nhật trạng thái, cấu hình giao hàng và phương thức thanh toán phù hợp. Kiểm tra thanh toán thực tế trước khi giao hàng.",
          "Dùng Kiểm tra SEO, Thống kê và Đánh giá để rà soát trang, theo dõi lượt truy cập và quản lý đánh giá thật.",
          "Nếu dùng tên miền riêng hoặc thanh toán online, hoàn tất cấu hình và xác minh kết nối trước khi nhận khách thật."
        ]
      }
    ],
    "links": [
      {
        "path": "/sites",
        "label": "Mở Website bán hàng",
        "feature": "sites"
      }
    ]
  },
  {
    "id": "business-os",
    "title": "PagePilot AI Business OS",
    "summary": "Điều hành theo mục tiêu, ưu tiên sản phẩm, duyệt kế hoạch và quản lý chi phí ước tính.",
    "blocks": [
      {
        "title": "Thiết lập và giao mục tiêu",
        "steps": [
          "Bật AI Agent cho workspace, mở AI Business OS và vào Thiết lập & ngân sách. Chỉ nhập chính sách và kiến thức được phép chia sẻ với dịch vụ AI.",
          "Chọn website đã xuất bản, nhập mục tiêu, chọn số sản phẩm hoặc sản phẩm cụ thể. AI có thể đề xuất chiến lược từ dữ liệu kinh doanh."
        ]
      },
      {
        "title": "Duyệt và triển khai",
        "steps": [
          "Duyệt kế hoạch để tiếp nhận các chiến dịch theo hạn mức chung. Mở chiến dịch khi đã tạo bản nháp để duyệt nội dung và lịch đăng thật.",
          "Video nhiều phân cảnh từ ảnh thật hỗ trợ tỷ lệ dọc, vuông và ngang, có chữ trên khung hình. Giọng đọc và Gemini cần dịch vụ tương ứng; không tự gọi dịch vụ trả phí nếu chưa xác nhận."
        ]
      },
      {
        "title": "Chăm sóc và tối ưu",
        "steps": [
          "Từ CRM, chuẩn bị đề xuất đơn hàng theo gợi ý mua hàng và kiểm tra giá, tồn kho. Xác nhận tạo liên kết sản phẩm; khách vẫn hoàn tất đặt hàng trên website.",
          "Theo dõi lượt truy cập, đơn đã thanh toán, dữ liệu đối thủ đã đồng bộ và đề xuất cải thiện. Ngân sách quảng cáo chỉ là đề xuất; xác nhận riêng trong module Quảng cáo."
        ],
        "note": "Trần chi phí được tính từ đơn giá ước tính của bạn, không phải hóa đơn API thực tế."
      }
    ],
    "links": [
      {
        "path": "/agents/business",
        "label": "Mở AI Business OS",
        "feature": "agents",
        "owner": true
      }
    ]
  },
  {
    "id": "workflow",
    "title": "Quy trình AI Agent tổng thể",
    "summary": "Một màn hình điều phối từ kho sản phẩm đến chiến dịch, tư vấn và báo cáo; các thao tác thật giữ bước duyệt của người quản lý.",
    "blocks": [
      {
        "title": "Thiết lập quy trình",
        "steps": [
          "Admin bật Agent sản phẩm và Sales Agent ở cài đặt toàn hệ thống. Chủ workspace bật Agent và nhập giọng thương hiệu, sau đó mở Quy trình AI Agent.",
          "Bật quy trình điều phối, tùy chọn tự đưa sản phẩm mới vào hàng đợi và dựng media từ ảnh sản phẩm. Lưu cấu hình quy trình.",
          "Khi bật tự tiếp nhận, lần xuất bản website mới cũng đưa sản phẩm đang bán, còn hàng đã nhập trước đó vào hàng đợi.",
          "Tiếp nhận toàn bộ kho hoặc sản phẩm đã chọn. Chọn chế độ ảnh/video từ ảnh thật; nếu muốn sinh Gemini tính phí cho nhóm sản phẩm, bật chế độ Gemini và xác nhận.",
          "Theo dõi Hàng đợi và trạng thái chiến dịch. Khi chờ duyệt, mở chiến dịch để kiểm tra nội dung, ảnh/video và lịch đăng; duyệt một lần cho tất cả bài đã chọn của chiến dịch."
        ]
      },
      {
        "title": "Tư vấn, đơn hàng và báo cáo",
        "steps": [
          "Ngay trong quy trình, chọn Fanpage và website, bật Sales Agent và tùy chọn tự tạo nháp khi webhook xác thực sẵn sàng. Lưu cài đặt từng Fanpage.",
          "Mở bản nháp tư vấn cần xử lý từ phần AI Sales Agent. Kiểm tra và xác nhận từng tin thật trong Inbox; các tin mới chưa biết nội dung không được duyệt trước.",
          "Mở Đơn hàng hoặc Thống kê theo website và Xem báo cáo trên chiến dịch đã duyệt. Agent chưa tự tạo đơn, thu tiền hay chỉnh ngân sách quảng cáo."
        ]
      },
      {
        "title": "Dừng và xử lý lỗi",
        "steps": [
          "Tắt quy trình điều phối để ngừng tiếp nhận từ hàng đợi; chiến dịch đã tiếp nhận vẫn do AI Agent quản lý. Muốn hủy lịch chờ, dùng Tắt Agent và hủy lịch tại Cài đặt Agent.",
          "Tắt công tắc toàn hệ thống nếu cần dừng Agent. Các yêu cầu đang thực hiện có thể hoàn tất, và tác vụ đang chờ có thể tiếp tục khi bật lại."
        ]
      }
    ],
    "links": [
      {
        "path": "/agents/workflow",
        "label": "Mở Quy trình AI Agent",
        "feature": "agents",
        "owner": true
      },
      {
        "path": "/agents",
        "label": "AI Agent",
        "feature": "agents",
        "owner": true
      }
    ]
  },
  {
    "id": "agents",
    "title": "AI Agent sản phẩm",
    "summary": "Tạo bản nháp nội dung từ sản phẩm, kiểm duyệt và lên lịch đăng Fanpage.",
    "blocks": [
      {
        "title": "Bật Agent trực tiếp trên PagePilot",
        "steps": [
          "Admin vào AI Agent → Bật/tắt Agent toàn hệ thống. Bật tạo bản nháp sản phẩm và bấm Lưu cấu hình hệ thống. Không cần mở Render để đổi công tắc.",
          "Chủ workspace vào Cài đặt Agent, nhập giọng thương hiệu, chọn tự tạo bản nháp nếu muốn rồi bấm Bật Agent hoặc Lưu cài đặt.",
          "Chỉ bật quyền đăng Fanpage thật khi đã kiểm tra bản nháp. Quyền toàn hệ thống không thay thế cấu hình và thao tác duyệt của từng workspace."
        ]
      },
      {
        "title": "Tạo chiến dịch và đăng bài",
        "steps": [
          "Chọn Website đã xuất bản, sản phẩm đang bán và mục tiêu Bán hàng, Nhận diện thương hiệu hoặc Tăng tin nhắn. Bấm Tạo bản nháp bằng AI và xem tiến độ ở mục Chiến dịch.",
          "Mở chiến dịch đã sẵn sàng. Kiểm tra mô tả, SEO, tối đa 3 bài đăng, FAQ, kịch bản và ảnh/video nếu có. Chỉnh sửa rồi Lưu bản nháp nếu có thay đổi.",
          "Ở Duyệt và lên lịch, chọn Fanpage, định dạng từng bài, giờ đăng đầu tiên, khoảng cách 60 đến 1.440 phút và tùy chọn SEO. Kiểm tra nội dung rồi bấm Xác nhận lên lịch.",
          "Theo dõi trạng thái từng bài trong Lịch đăng Fanpage. Đã lên lịch không có nghĩa là đã đăng thành công. Kịch bản video không phải video đã dựng."
        ]
      },
      {
        "title": "Đo hiệu quả chiến dịch",
        "steps": [
          "Mở chiến dịch đã duyệt → Hiệu quả chiến dịch → Xem báo cáo. Theo dõi phiên truy cập từ link chiến dịch, thêm giỏ, đặt hàng, đơn đã thanh toán và tỷ lệ chuyển đổi.",
          "Số liệu dựa trên lượt truy cập website có UTM của chiến dịch, không phải toàn bộ tương tác Facebook, lợi nhuận hoặc ROAS."
        ]
      },
      {
        "title": "Tắt và kiểm soát Agent",
        "steps": [
          "Admin tắt công tắc toàn hệ thống để dừng xử lý mới; tác vụ đang thực hiện có thể hoàn tất và tác vụ đang chờ có thể tiếp tục khi bật lại.",
          "Để hủy lịch Agent đang chờ trong workspace, dùng Tắt Agent và hủy lịch hoặc Hủy chiến dịch tương ứng. Không thể thu hồi bài đã đăng bằng công tắc này."
        ]
      }
    ],
    "links": [
      {
        "path": "/agents",
        "label": "AI Agent",
        "feature": "agents",
        "owner": true
      }
    ]
  },
  {
    "id": "agent-media",
    "title": "Tạo ảnh và video bằng AI Agent",
    "summary": "Hai chế độ media trong chiến dịch sản phẩm: dựng từ ảnh thật và sinh ảnh/video mới bằng Gemini AI.",
    "blocks": [
      {
        "title": "Dựng ảnh quảng cáo và video từ ảnh sản phẩm",
        "steps": [
          "Vào AI Agent → Tạo chiến dịch sản phẩm, chọn website và sản phẩm. Đánh dấu Tạo ảnh quảng cáo và video ngắn từ ảnh sản phẩm rồi bấm Tạo bản nháp bằng AI.",
          "Agent dùng tối đa 3 ảnh sản phẩm để dựng ảnh vuông 1080 × 1080 và video dọc 720 × 1280, không có nhạc. Chế độ này cần kho R2/S3 công khai và FFmpeg trên backend.",
          "Nếu muốn chiến dịch tự tạo khi thêm sản phẩm cũng có media, đánh dấu Tự chuẩn bị ảnh và video cho chiến dịch tự động trong Cài đặt Agent rồi lưu."
        ]
      },
      {
        "title": "Sinh ảnh và video mới bằng Gemini AI",
        "steps": [
          "Trong chiến dịch thủ công, bật thêm Sinh ảnh và video bằng Gemini AI (có thể tính phí). Agent dùng ảnh sản phẩm tham chiếu để sinh tối đa một ảnh và một cảnh video mỗi chiến dịch.",
          "Nếu ô Gemini bị mờ, quản trị viên cần bật dịch vụ media AI và cấu hình khóa/model Gemini ảnh và video, R2/S3 và FFmpeg trên máy chủ. Công tắc Agent thông thường không đủ để bật Gemini.",
          "Chế độ Gemini mặc định tắt và không chạy tự động khi thêm sản phẩm. Chỉ dùng khi chấp nhận chi phí và có quyền gửi ảnh tham chiếu đến nhà cung cấp."
        ],
        "note": "Video AI cần được xem kỹ để tránh biến dạng sản phẩm hoặc nhãn. Nếu sinh media lỗi, Agent có thể giữ ảnh/video gốc hoặc bản dựng; kiểm tra cảnh báo và không tạo lại liên tục để tránh phí."
      },
      {
        "title": "Xem thành phẩm và lên lịch",
        "steps": [
          "Chờ chiến dịch sẵn sàng, mở mục Ảnh và video chiến dịch. Nhãn dưới thành phẩm cho biết ảnh/video gốc, do Agent dựng hoặc sinh bằng Gemini AI.",
          "Trong Duyệt và lên lịch, chọn Chỉ văn bản, Ảnh sản phẩm hoặc Video sản phẩm cho từng bài nếu media có sẵn. Kiểm tra trước khi xác nhận lịch đăng.",
          "Nếu chỉ muốn dựng video riêng thay vì chiến dịch Agent, dùng mục Tạo video. Tính năng đó và hạn mức riêng vẫn được giữ nguyên."
        ]
      }
    ],
    "links": [
      {
        "path": "/agents",
        "label": "AI Agent",
        "feature": "agents",
        "owner": true
      },
      {
        "path": "/video-studio",
        "label": "Mở Tạo video",
        "feature": "posts"
      }
    ]
  },
  {
    "id": "social-video",
    "title": "Video Autopilot đa kênh",
    "summary": "Tự tạo video sản phẩm và gửi theo lịch được chủ workspace duyệt một lần.",
    "blocks": [
      {
        "title": "Thiết lập và duyệt lịch",
        "steps": [
          "Mở AI Agent → Video Autopilot. Bật Agent và quyền đăng thật trong cài đặt AI Agent, kiểm tra kho video R2/S3 và FFmpeg.",
          "Chọn website đã xuất bản, tất cả hoặc từng sản phẩm, tần suất và giờ bắt đầu. Agent luân phiên một sản phẩm còn hàng có ảnh mỗi lượt.",
          "Chọn Fanpage, kiểm tra Instagram liên kết, kết nối YouTube hoặc TikTok nếu máy chủ đã được cấu hình OAuth. Chọn quyền riêng tư YouTube và xác nhận nội dung.",
          "Duyệt kế hoạch một lần để tự tạo và gửi video. Chọn Tạm dừng để hủy lượt chưa gửi."
        ]
      },
      {
        "title": "Theo dõi và xử lý kết quả",
        "steps": [
          "Xem video, caption và trạng thái từng kênh. Trạng thái nền tảng đã nhận video chưa chắc đã công khai. Nếu không rõ kết quả, kiểm tra trực tiếp trước khi đăng lại.",
          "Muốn đăng ngay trong PagePilot, chọn Cấp quyền đăng trực tiếp rồi duyệt lại kế hoạch. Trong 7 ngày, mở lịch sử → Xem và đăng TikTok, kiểm tra video, sửa caption, chọn quyền riêng tư và xác nhận nội dung thương mại.",
          "TikTok nhận bản nháp nếu đã cấp quyền Upload; mở ứng dụng TikTok để hoàn tất đăng. Nếu chưa kết nối API, tải MP4, sao chép caption và đăng thủ công."
        ],
        "note": "Lịch chạy cần máy chủ hoạt động liên tục; Agent bỏ qua lượt quá hạn và không đăng bù hàng loạt. Video AI có thể phát sinh chi phí và sai khác ảnh sản phẩm."
      }
    ],
    "links": [
      {
        "path": "/agents/social-video",
        "label": "Mở Video Autopilot",
        "feature": "agents",
        "owner": true
      }
    ]
  },
  {
    "id": "catalog",
    "title": "Xử lý nhiều sản phẩm",
    "summary": "Dùng hàng đợi bền vững để lưu và xử lý nhiều sản phẩm theo hạn mức AI hiện có.",
    "blocks": [
      {
        "title": "Giới hạn của phiên bản hiện tại",
        "steps": [
          "Mỗi workspace được tạo tối đa 3 chiến dịch sản phẩm trong 24 giờ liên tục. Tạo thủ công, tự tạo nháp cũ và quy trình điều phối cùng dùng hạn mức này.",
          "Ví dụ: đưa 100 sản phẩm vào Quy trình AI Agent khi chưa dùng hạn mức. Tối đa 3 chiến dịch được tiếp nhận trước, 97 sản phẩm còn lại vẫn lưu trong hàng đợi và được xử lý dần khi còn lượt.",
          "Nếu chưa bật quy trình và dùng tự tạo nháp cũ, sản phẩm vượt hạn mức không tự xếp hàng. Có thể mở quy trình và tiếp nhận kho hiện có để bổ sung."
        ]
      },
      {
        "title": "Cách vận hành kho lớn",
        "steps": [
          "Mở Quy trình AI Agent, bật quy trình, chọn website đã xuất bản và tiếp nhận tất cả sản phẩm đang bán, còn hàng hoặc chọn từng sản phẩm.",
          "Dùng Ưu tiên cho sản phẩm quan trọng. Hàng đợi không thêm trùng cùng sản phẩm; nếu sản phẩm hết hàng hoặc thiếu điều kiện, xem lỗi rồi đưa lại vào hàng đợi sau khi sửa.",
          "Hạn mức vẫn là 3 chiến dịch trong 24 giờ. Việc lưu hàng đợi không thu phí AI; chi phí phát sinh khi worker gọi nhà cung cấp. Để kiểm soát phí, Gemini media cần xác nhận riêng."
        ],
        "note": "Hàng đợi xử lý từ từ, không tự tăng hạn mức hoặc ngân sách. Nếu tác vụ auto bị gián đoạn trước lúc ghi DB, hãy dùng tiếp nhận hàng loạt để tìm lại sản phẩm còn thiếu."
      }
    ],
    "links": [
      {
        "path": "/agents/workflow",
        "label": "Mở Quy trình AI Agent",
        "feature": "agents",
        "owner": true
      },
      {
        "path": "/agents",
        "label": "AI Agent",
        "feature": "agents",
        "owner": true
      },
      {
        "path": "/sites",
        "label": "Mở Website bán hàng",
        "feature": "sites"
      }
    ]
  },
  {
    "id": "sales",
    "title": "AI Sales Agent trong Hộp thư",
    "summary": "Hỗ trợ tư vấn dựa trên thông tin sản phẩm thực tế và giữ quyền kiểm soát gửi tin của nhân viên.",
    "blocks": [
      {
        "title": "Thiết lập cho từng Fanpage",
        "steps": [
          "Admin bật tạo bản nháp tư vấn trong mục Bật/tắt Agent toàn hệ thống. Chủ workspace vào Hộp thư đa Page, mở một hội thoại và khối AI Sales Agent.",
          "Bấm Cài đặt Sales Agent, chọn website đã xuất bản phù hợp với Fanpage, bật Sales Agent cho Fanpage này rồi Lưu cài đặt.",
          "Tùy chọn tự tạo nháp khi khách nhắn chỉ hoạt động khi webhook đã được xác thực. Khi chưa có, dùng chức năng tạo nháp thủ công nếu tin nhắn đủ điều kiện."
        ]
      },
      {
        "title": "Tư vấn và duyệt gửi",
        "steps": [
          "Chọn Tự nhận diện sản phẩm hoặc sản phẩm cụ thể, bấm Tạo nháp tư vấn. Kiểm tra nội dung, giá, tình trạng hàng và đường dẫn sản phẩm.",
          "Chỉ khi đã cấp quyền gửi thật, tin nhắn webhook được xác thực còn trong khung 24 giờ và không có xung đột với tự động trả lời cũ, mới có thể Duyệt và gửi Sales Agent.",
          "Kiểm tra bản nháp mới nhất trước khi gửi; nếu Agent chuyển tiếp hoặc thông tin chưa chắc chắn, hãy để nhân viên xử lý. Không gửi lại khi chưa rõ kết quả gửi trước đó."
        ],
        "note": "Sales Agent giới hạn 30 bản nháp mới mỗi workspace trong 24 giờ, riêng với hạn mức sản phẩm. Agent chưa tự tạo đơn, chốt đơn, cập nhật CRM hoặc gửi mà không duyệt."
      }
    ],
    "links": [
      {
        "path": "/inbox",
        "label": "Mở Hộp thư đa Page",
        "feature": "inbox"
      },
      {
        "path": "/agents",
        "label": "AI Agent",
        "feature": "agents",
        "owner": true
      }
    ]
  },
  {
    "id": "inbox",
    "title": "Hộp thư và CSKH tự động",
    "summary": "Quản lý hội thoại nhiều Page và chăm sóc khách đúng phạm vi được phép.",
    "blocks": [
      {
        "title": "Quản lý hội thoại",
        "steps": [
          "Vào Hộp thư đa Page, chọn Fanpage, tìm hội thoại và trả lời khách. Dùng ghi chú, phân loại, phân công khách hoặc mẫu tin nhắn sẵn có khi phù hợp.",
          "Nếu dùng AI Gợi ý hoặc AI Auto cũ, kiểm tra cài đặt từng Page. Đây là tính năng độc lập với Sales Agent mới."
        ]
      },
      {
        "title": "Chăm sóc khách cũ",
        "steps": [
          "Vào CSKH tự động, đồng bộ khách Meta hoặc người đã đăng ký nhận tin nếu cần. Tạo chiến dịch, chọn Fanpage, nhóm nhận phù hợp, nội dung và khoảng cách gửi.",
          "Kiểm tra điều kiện nhận tin, sự đồng ý của khách và chính sách Meta trước khi chạy. Theo dõi tiến độ, lỗi và dừng chiến dịch nếu có vấn đề."
        ]
      }
    ],
    "links": [
      {
        "path": "/inbox",
        "label": "Mở Hộp thư đa Page",
        "feature": "inbox"
      },
      {
        "path": "/broadcasts",
        "label": "Mở CSKH tự động",
        "feature": "broadcasts"
      }
    ]
  },
  {
    "id": "content",
    "title": "Đăng bài, tự động đăng và video",
    "summary": "Dùng công cụ nội dung hiện có độc lập với AI Agent sản phẩm.",
    "blocks": [
      {
        "title": "Lên lịch đăng bài",
        "steps": [
          "Vào Lên lịch đăng bài, soạn nội dung hoặc dùng AI gợi ý nếu đã cấu hình. Thêm ảnh hoặc video, chọn Fanpage và thời gian hẹn đăng.",
          "Kiểm tra nội dung, quyền sử dụng media và lịch. Lưu lịch hoặc đăng theo chức năng hiện có; kiểm tra Hàng đợi & Lịch sử đăng bài để biết kết quả."
        ]
      },
      {
        "title": "Tự động đăng theo nguồn",
        "steps": [
          "Vào Tự động đăng, chọn Tạo luật. Cung cấp nguồn video bạn có quyền sử dụng, chọn Fanpage đích, hạn mức, khung giờ và khoảng cách giữa các bài.",
          "Theo dõi Nhật ký video và tạm dừng luật riêng khi cần. Chỉ tái sử dụng hình ảnh, âm thanh và video mà bạn có quyền sử dụng."
        ]
      },
      {
        "title": "Tạo video",
        "steps": [
          "Vào Tạo video, chọn video nguồn, cắt ghép, thêm nội dung và âm thanh được phép dùng. Tạo cảnh bằng AI nếu máy chủ đã cấu hình nhà cung cấp.",
          "Chờ video dựng xong, xem trước rồi chọn đăng lên Fanpage hoặc sử dụng nội dung theo lịch."
        ]
      }
    ],
    "links": [
      {
        "path": "/posts",
        "label": "Mở Lên lịch đăng bài",
        "feature": "posts"
      },
      {
        "path": "/auto-post",
        "label": "Mở Tự động đăng",
        "feature": "posts"
      },
      {
        "path": "/video-studio",
        "label": "Mở Tạo video",
        "feature": "posts"
      }
    ]
  },
  {
    "id": "competitors",
    "title": "Phân tích đối thủ",
    "summary": "Theo dõi nội dung công khai để lên ý tưởng cho thương hiệu của bạn.",
    "blocks": [
      {
        "title": "Theo dõi và nghiên cứu",
        "steps": [
          "Vào Phân tích đối thủ, thêm nguồn hoặc bài viết/video công khai vào danh sách theo dõi, nhập ngành hàng và thông tin sản phẩm khi cần.",
          "Xem kết quả khả dụng để tìm chủ đề, định dạng, ưu đãi và tương tác. Dữ liệu có thể không đầy đủ do quyền truy cập hoặc giới hạn nền tảng.",
          "Tạo nội dung riêng từ nhận xét của bạn, không sao chép nguyên bài, hình ảnh hoặc video của đối thủ."
        ]
      }
    ],
    "links": [
      {
        "path": "/competitors",
        "label": "Mở Phân tích đối thủ",
        "feature": "competitors"
      }
    ]
  },
  {
    "id": "ads",
    "title": "Quản lý quảng cáo",
    "summary": "Kết nối tài khoản quảng cáo, xem hiệu quả và kiểm soát chi tiêu.",
    "blocks": [
      {
        "title": "Kết nối và kiểm tra chiến dịch",
        "steps": [
          "Chủ workspace vào Quảng cáo, bấm Kết nối tài khoản và làm theo hướng dẫn của nền tảng Facebook Ads, Google Ads hoặc TikTok Ads tương ứng.",
          "Chọn tài khoản đã kết nối, xem chi phí và kết quả. Khi tạo hoặc chỉnh sửa chiến dịch, xác minh đối tượng, nội dung, ngân sách và trạng thái trước khi lưu.",
          "Kiểm tra số liệu thực tế của nền tảng trước khi tăng ngân sách. Agent sản phẩm và Sales Agent hiện không tự điều chỉnh chi tiêu quảng cáo."
        ]
      }
    ],
    "links": [
      {
        "path": "/ads",
        "label": "Mở Quảng cáo",
        "owner": true
      }
    ]
  },
  {
    "id": "access",
    "title": "Tài khoản, phân quyền và AI",
    "summary": "Phân quyền đúng vai trò, bảo vệ khoá bí mật và dữ liệu của khách hàng.",
    "blocks": [
      {
        "title": "Vai trò và giới hạn",
        "steps": [
          "Admin vào Khách hàng để cấp tính năng, đặt giới hạn Page/website/nhân viên, quản lý trạng thái tài khoản. Chế độ xem như khách hàng chỉ cho phép xem dữ liệu.",
          "Chủ workspace vào Nhân viên để thêm tài khoản và cấp quyền phù hợp. Nhân viên chỉ sử dụng chức năng được cấp và hội thoại thuộc phạm vi quyền của mình.",
          "Nếu bạn không nhìn thấy AI Agent, hãy yêu cầu admin kiểm tra quyền AI Agent, AI và Website bán hàng. Sales Agent còn cần quyền Hộp thư đa Page."
        ]
      },
      {
        "title": "Cấu hình và sử dụng AI an toàn",
        "steps": [
          "Admin mở Hộp thư đa Page, chọn Cài đặt API Key AI để cấu hình nhà cung cấp, API key và model hợp lệ. Công tắc Agent chỉ bật chức năng, không tự tạo API key.",
          "Không nhập khóa bí mật hoặc dữ liệu khách hàng không cần thiết vào nội dung AI. Chỉ bật tự động tư vấn khi có cơ sở phù hợp để xử lý dữ liệu tin nhắn.",
          "Đối chiếu giá, tồn kho, chính sách và nội dung AI trước khi duyệt. AI có thể trả lời sai, không thay thế quyết định của người quản lý."
        ]
      }
    ],
    "links": [
      {
        "path": "/admin/customers",
        "label": "Mở Khách hàng",
        "admin": true
      },
      {
        "path": "/team",
        "label": "Mở Nhân viên",
        "owner": true
      }
    ]
  },
  {
    "id": "faq",
    "title": "Xử lý lỗi thường gặp",
    "summary": "Kiểm tra từng nguyên nhân trước khi thử lại; không bấm gửi hoặc đăng liên tục khi chưa biết kết quả.",
    "blocks": [
      {
        "title": "Agent báo chưa bật hoặc nút bị mờ",
        "steps": [
          "Kiểm tra quyền tài khoản, công tắc toàn hệ thống, cấu hình workspace hoặc Fanpage tương ứng. Admin lưu cấu hình rồi tải lại trang; nếu backend chưa sẵn sàng, kiểm tra trạng thái hệ thống."
        ]
      },
      {
        "title": "Không thấy sản phẩm hoặc không tạo được bản nháp",
        "steps": [
          "Kiểm tra website đã xuất bản, sản phẩm còn bán và còn hàng, hạn mức 24 giờ, cấu hình nhà cung cấp AI. Nếu nháp lỗi, xem lý do và dùng Thử lại khi còn lượt; nếu sản phẩm đã đổi, tạo chiến dịch mới."
        ]
      },
      {
        "title": "Không thấy lựa chọn tạo video AI hoặc chưa có video",
        "steps": [
          "Tải lại PagePilot, vào AI Agent → Tạo chiến dịch sản phẩm. Nếu thiếu ô tạo ảnh/video, kiểm tra phiên bản triển khai; nếu Gemini bị mờ, kiểm tra dịch vụ media AI và cấu hình backend.",
          "Nếu chiến dịch chỉ có kịch bản hoặc cảnh báo media, kiểm tra ảnh sản phẩm, kho R2/S3, FFmpeg và nhà cung cấp Gemini. Mở chủ đề tạo ảnh và video bằng AI Agent để xem hướng dẫn."
        ]
      },
      {
        "title": "Đã lên lịch nhưng bài chưa đăng",
        "steps": [
          "Kiểm tra ngày giờ, kết nối và quyền Fanpage, quyền đăng thật và trạng thái từng bài. Nếu kết quả chưa rõ, đối chiếu trực tiếp Fanpage trước khi thử lại để tránh đăng trùng."
        ]
      },
      {
        "title": "Sales Agent không cho gửi",
        "steps": [
          "Kiểm tra quyền gửi thật, tin nhắn mới nhất, webhook xác thực trong 24 giờ, thông tin sản phẩm và AI Auto cũ. Nếu gửi chưa rõ kết quả, kiểm tra Inbox/Messenger thay vì gửi lại ngay."
        ]
      },
      {
        "title": "Fanpage hoặc website mất kết nối",
        "steps": [
          "Kiểm tra kết nối Facebook, token và quyền của tài khoản quản lý Page; với website, kiểm tra trạng thái xuất bản và tên miền. Nếu sự cố kéo dài, liên hệ admin kèm mô tả lỗi, không gửi token hoặc mật khẩu."
        ]
      }
    ],
    "links": [
      {
        "path": "/",
        "label": "Mở Tổng quan"
      }
    ]
  }
]
